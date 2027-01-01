package analyze

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// The patterns below name the parts of a log line that change between repeats
// of one event. They are deliberately narrow: a number is volatile only when
// its shape or its key says so, so status codes, exit codes, ports and line
// numbers always tell lines apart. A token with a slash is never touched,
// which keeps paths.
var (
	logToken = lazyre.New(`[^\s=\[\]()"'{},;]+`)
	// A time of day, alone or after a date, a UUID, a duration, or an nginx
	// access-log stamp. A date on its own is not volatile.
	volatileToken = lazyre.New(`^(?:` +
		`(?:\d{4}-\d\d-\d\dT)?\d\d:\d\d:\d\d(?:[.,]\d+)?(?:Z|[+-]\d\d:?\d\d)?` +
		`|\d\d/[A-Z][a-z]{2}/\d{4}(?::\d\d){3}` +
		`|[0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}` +
		`|(?:\d+h)?(?:\d+m)?\d+(?:\.\d+)?(?:ns|us|µs|ms|s)` +
		`)$`)
	hexToken = lazyre.New(`^[0-9a-f]{8,}$`)
	// The date in front of a space-separated time at the start of a line.
	leadingDate = lazyre.New(`^(\[?)\d{4}[-/]\d\d[-/]\d\d (\d\d:\d\d:\d\d)`)
	// Values that their key marks as an ID, a counter or a duration.
	volatileKeyed = lazyre.New(`(?i)(^|[\s"'{,(\[]|x-)(` +
		`(?:request|req|trace|span|correlation)[_-]?id"?(?:\s*[=:]\s*|\s+)"?[\w-]*\d[\w-]*` +
		`|(?:seq|seqno|attempt|iteration)"?(?:\s*[=:]\s*|\s+)"?\d+` +
		`|(?:duration|latency|elapsed|took)(?:_ms|_us|_ns|_s|_seconds)?"?\s*[=:]\s*"?\d+(?:\.\d+)?\b)`)
	keyedValue  = lazyre.New(`[\w.-]+$`)
	durationKey = lazyre.New(`(?i)(?:duration|latency|elapsed|took)`)
)

// logTemplate returns line with its volatile parts blanked, and the durations
// among them: seconds for a value with a unit, the bare number for a value only
// its key marks. Indented lines are stack frames and structured detail, so they
// stay as written.
func logTemplate(line string) (string, []float64) {
	if line != strings.TrimLeft(line, " \t") {
		return line, nil
	}
	var durs []float64
	line = leadingDate.ReplaceAllString(line, "${1}${2}")
	// Whole tokens go first, so "duration=1.5s" is read with its unit.
	line = logToken.ReplaceAllStringFunc(line, func(tok string) string {
		word := strings.TrimRight(tok, ":.")
		hexID := hexToken.MatchString(word) &&
			strings.ContainsAny(word, "abcdef") && strings.ContainsAny(word, "0123456789")
		if hexID || volatileToken.MatchString(word) {
			if d, err := time.ParseDuration(word); err == nil {
				// The floor keeps sub-millisecond jitter from splitting runs.
				durs = append(durs, max(d.Seconds(), 0.001))
			}
			return "*" + tok[len(word):]
		}
		return tok
	})
	line = volatileKeyed.ReplaceAllStringFunc(line, func(s string) string {
		v := s[strings.LastIndexAny(s, " \t:=\"")+1:]
		if n, err := strconv.ParseFloat(v, 64); err == nil && durationKey.MatchString(s) {
			key, _, _ := strings.Cut(strings.ToLower(s), v)
			key = strings.TrimRight(key, " \t:=\"")
			switch {
			case strings.HasSuffix(key, "_ms"):
				durs = append(durs, max(n/1e3, 0.001))
			case strings.HasSuffix(key, "_us"):
				durs = append(durs, max(n/1e6, 0.001))
			case strings.HasSuffix(key, "_ns"):
				durs = append(durs, max(n/1e9, 0.001))
			default:
				durs = append(durs, max(n, 1))
			}
		}
		return keyedValue.ReplaceAllString(s, "*")
	})
	return line, durs
}

// A duration is an outlier when it is this many times another one in the run
// and at least outlierFloor seconds apart from it, which lets jitter fold.
const (
	outlierRatio = 5
	outlierFloor = 0.01
)

// sameMagnitude reports whether no duration is an outlier against the others in
// the run, and widens the run's bounds when so. An outlier ends the run, so it
// is printed.
func sameMagnitude(low, high, durs []float64) bool {
	if len(durs) != len(low) {
		return false
	}
	for i, d := range durs {
		lo, hi := min(low[i], d), max(high[i], d)
		if hi >= outlierRatio*lo && hi-lo >= outlierFloor {
			return false
		}
	}
	for i, d := range durs {
		low[i], high[i] = min(low[i], d), max(high[i], d)
	}
	return true
}

// FoldLog compacts a log without omitting a distinct line: a run of more than
// three consecutive lines that differ only in volatile parts becomes its first
// line and a count. Order is kept. The second result reports that lines were
// folded, so the caller discloses a way back through recall.
func FoldLog(text string) (string, bool) {
	text = strings.TrimRight(text, "\n")
	lines := strings.Split(text, "\n")
	// Limit multi-line templates to explicit progress levels. Diagnostic
	// records, including variable request IDs, must remain visible.
	lines = foldProgress(lines)
	var out []string
	for i := 0; i < len(lines); {
		if sensitiveLog.MatchString(lines[i]) || strings.HasPrefix(lines[i], "[repeat ") {
			out = append(out, lines[i])
			i++
			continue
		}
		key, low := logTemplate(lines[i])
		high := slices.Clone(low)
		j, same := i+1, true
		for ; j < len(lines); j++ {
			if sensitiveLog.MatchString(lines[j]) {
				break
			}
			next, durs := logTemplate(lines[j])
			if next != key || !sameMagnitude(low, high, durs) {
				break
			}
			same = same && lines[j] == lines[i]
		}
		switch n := j - i; {
		case n <= 3:
			out = append(out, lines[i:j]...)
		case same:
			out = append(out, lines[i], fmt.Sprintf("  (×%d)", n))
		default:
			out = append(out, lines[i], fmt.Sprintf("  (×%d similar)", n))
		}
		i = j
	}
	folded := strings.Join(out, "\n")
	return folded, len(folded) < len(text)
}

var sensitiveLog = lazyre.New("(?i)\\b(warn(ing)?|error|fatal|failed|failure|panic|exception|traceback|critical|denied)\\b")

func foldProgress(lines []string) []string {
	eligible := func(line string) bool {
		return (strings.HasPrefix(line, "INFO ") || strings.HasPrefix(line, "DEBUG ")) && !sensitiveLog.MatchString(line)
	}
	var out []string
	for i := 0; i < len(lines); {
		if !eligible(lines[i]) {
			out = append(out, lines[i])
			i++
			continue
		}
		j := i + 1
		for j < len(lines) && eligible(lines[j]) {
			j++
		}
		view, changed := compactRuns(lines[i:j], 6, true)
		if changed && !guard.ExactSeries(strings.Join(lines[i:j], "\n"), strings.Join(view, "\n")) {
			view = lines[i:j]
		}
		out = append(out, view...)
		i = j
	}
	return out
}
