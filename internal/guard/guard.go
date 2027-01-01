// Package guard checks whether a reduced view omits distinct diagnostic lines.
package guard

import (
	"bytes"
	"maps"
	"slices"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// danger matches the words a failure report is made of. It covers the plain
// words in any case, CamelCase and all-caps exception names (ValueError,
// INTERNALERROR, IllegalArgumentException), the upper-case ERR tag (npm ERR!,
// but not errgroup or err=nil), the kernel's
// signal names and Kubernetes' failure reasons.
var danger = lazyre.New(`(?i)\b(errors?|fatal|panic|panicked|fail|failed|failures?|exception|traceback|segfault|segmentation fault|aborted|denied)\b` +
	`|\b([A-Z][A-Za-z]*Error|[A-Z]+ERROR|[A-Z][A-Za-z]*Exception)\b` +
	`|(?-i:\bERR(!|\b))|\b(SIGSEGV|SIGABRT|SIGBUS|OOMKilled|CrashLoopBackOff|ErrImagePull|ImagePullBackOff|RunContainerError)\b`)

// benign removes the phrases that contain a danger word but report success:
// "0 failed", "no errors", "errors: 0". Without this a summary such as
// "pytest: 0 passed, 0 failed" would count as a diagnostic and defeat the
// check it exists for.
var benign = lazyre.New(`(?i)\b(0|no|zero)\s+(errors?|failed|failures?|panics?)\b|\b(errors?|failed|failures?)\s*[:=]\s*0\b`)

// passing marks lines that name a passing test or step. A test called
// TestErrorHandling is not an error.
var passing = lazyre.New(`^\s*(--- PASS:|=== (?:RUN|PAUSE|CONT|NAME)\s|ok\t|PASS$)|\bPASSED\s*(?:\[\s*\d+%\])?\s*$|\.\.\. ok\s*$`)

// keywords are the lowercase stems the danger pattern can match. A buffer
// containing none of them cannot contain a diagnostic, and bytes.Contains is
// vectorized, so this rejects a clean log without running any regex.
var keywords = [][]byte{
	[]byte("error"), []byte("fatal"), []byte("panic"), []byte("fail"),
	[]byte("exception"), []byte("traceback"), []byte("segfault"),
	[]byte("segmentation fault"), []byte("aborted"), []byte("denied"),
	[]byte("err"), []byte("sigsegv"), []byte("sigabrt"), []byte("sigbus"),
	[]byte("oomkilled"), []byte("crashloopbackoff"), []byte("imagepullbackoff"),
}

func mayContainDanger(b []byte) bool {
	lower := bytes.ToLower(b)
	for _, k := range keywords {
		if bytes.Contains(lower, k) {
			return true
		}
	}
	return false
}

// HasDiagnostic reports whether b has at least one error-like line.
func HasDiagnostic(b []byte) bool {
	if !mayContainDanger(b) {
		return false
	}
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		if isDiagnostic(line) {
			return true
		}
	}
	return false
}

func isDiagnostic(line []byte) bool {
	if !danger.Match(line) || passing.Match(line) {
		return false
	}
	return danger.Match(benign.ReplaceAll(line, nil))
}

// Hides errs on the side of retaining the original text if any distinct
// diagnostic disappears. Normalize only familiar test runner decorations.
func Hides(raw, text []byte) bool {
	if bytes.Equal(raw, text) {
		return false
	}
	if bytes.HasPrefix(text, []byte(PathsHeader)) {
		return !SamePaths(raw, text)
	}
	if bytes.HasPrefix(text, []byte(SearchHeader)) {
		return !SameSearch(raw, text)
	}
	if bytes.Contains(text, []byte(FindingsPrefix)) && !bytes.Contains(raw, []byte(FindingsPrefix)) {
		return !ExactFindings(string(raw), string(text))
	}
	if bytes.Contains(raw, []byte("✖ ")) && bytes.Contains(raw, []byte(" problem")) {
		if bytes.Contains(text, []byte("[repeat ")) && sameSeries(raw, text) {
			return false
		}
		return !sameStylish(raw, text)
	}
	if SameMypy(raw, text) {
		return false
	}
	if SameMaven(raw, text) {
		return false
	}
	return len(Missing(raw, text)) > 0
}

// Missing compares distinct diagnostics, including compact position lists.
// A folded line may only stand for as many source bytes as actually exist.
func Missing(raw, text []byte) []string {
	if bytes.Contains(text, []byte("[repeat ")) && sameSeries(raw, text) {
		return nil
	}
	if !mayContainDanger(raw) {
		return nil
	}
	kept := map[string]bool{}
	remaining := len(raw)
	var rawCounts map[string]int
	countRaw := func(id string) int {
		if rawCounts == nil {
			rawCounts = map[string]int{}
			rest := raw
			for len(rest) > 0 {
				line := rest
				if i := bytes.IndexByte(rest, '\n'); i >= 0 {
					line, rest = rest[:i], rest[i+1:]
				} else {
					rest = nil
				}
				if id := identity(string(line)); id != "" {
					rawCounts[id]++
				}
			}
		}
		return rawCounts[id]
	}
	for _, line := range DiagnosticLines(text) {
		kept[identity(line)] = true
		if m := lintPositions.FindStringSubmatch(line); m != nil {
			for _, pos := range strings.Split(m[1], ",") {
				remaining -= len(pos) + len(m[2])
				if remaining < 0 {
					break
				}
				kept[pos+m[2]] = true
			}
		}
		if m := mypyFold.FindStringSubmatch(line); m != nil {
			for _, pos := range strings.Split(m[2], ",") {
				kept[m[1]+pos+": "+m[3]+": "+m[4]] = true
			}
		}
		if m := span.FindStringSubmatch(line); m != nil {
			a, err1 := strconv.Atoi(m[3])
			z, err2 := strconv.Atoi(m[4])
			n, err3 := strconv.Atoi(m[6])
			step := 1
			if m[8] != "" {
				step, _ = strconv.Atoi(m[8])
			}
			if err1 != nil || err2 != nil || err3 != nil || n < 2 || step < 1 || z < a || (z-a)%step != 0 || (z-a)/step != n-1 {
				continue
			}
			if m[2] == "(" && m[7] == "" {
				continue
			}
			for j := 0; j < n; j++ {
				remaining -= len(m[1]) + len(m[5]) + 1
				if remaining < 0 {
					break
				}
				loc := m[1] + m[2] + strconv.Itoa(a+j*step)
				if m[7] != "" {
					if m[2] == "(" {
						loc += "," + m[7]
					} else {
						loc += ":" + m[7]
					}
				}
				kept[loc+m[5]] = true
			}
		}
		if m := singleSpan.FindStringSubmatch(line); m != nil {
			n, err := strconv.Atoi(m[6])
			col := m[4]
			if col == "" {
				col = m[7]
			}
			if err != nil || n < 2 || m[8] != "" {
				continue
			}
			var loc string
			if m[2] == "(" {
				loc = m[1] + "(" + m[3]
				if col != "" {
					loc += "," + col
				}
				loc += m[5]
			} else {
				loc = m[1] + ":" + m[3]
				if col != "" {
					loc += ":" + col
				}
				loc += m[5]
			}
			if countRaw(loc) >= n {
				kept[loc] = true
			}
		}
	}
	var missing []string
	for _, line := range DiagnosticLines(raw) {
		id := identity(line)
		if id == "" && len(kept) > 0 {
			continue
		}
		if kept[id] {
			continue
		}
		if m := swiftEcho.FindStringSubmatch(line); m != nil && bytes.Contains(text, []byte(m[1])) {
			continue
		}
		missing = append(missing, line)
	}
	return missing
}

var span = lazyre.New(`^(.+?)([:(])(\d+)-(\d+)(\)?: .+)  \(×(\d+)\)(?: \[col (\d+)\])?(?: \[step (\d+)\])?$`)
var singleSpan = lazyre.New(`^(.+?)([:(])(\d+)(?::(\d+))?(\)?: .+)  \(×(\d+)\)(?: \[col (\d+)\])?(?: \[step (\d+)\])?$`)
var lintPositions = lazyre.New(`^(\d+:\d+(?:,\d+:\d+)+)(  error  .+)$`)
var mypyFold = lazyre.New(`^(.+?:)(\d+(?::\d+)?(?:,\d+(?::\d+)?)+): (error|note|warning): (.*)$`)
var swiftEcho = lazyre.New(`^\|\s+[-\x60|]+ (error: .+)$`)
var markdown = lazyre.New(`^(.+:\d+:\d+) error (MD\d+)(?:/[\w-]+)? (.*)$`)

func identity(line string) string {
	line = strings.TrimSpace(line)
	if m := markdown.FindStringSubmatch(line); m != nil {
		return m[1] + ": error " + m[2] + ": " + m[3]
	}
	for _, prefix := range []string{"--- FAIL: ", "[FAIL] ", "FAIL "} {
		if name, ok := strings.CutPrefix(line, prefix); ok {
			if i := strings.LastIndex(name, " ("); i >= 0 && strings.HasSuffix(name, "s)") {
				name = name[:i]
			}
			return "FAIL " + name
		}
	}
	if line == "FAIL" {
		return ""
	}
	return line
}

// DiagnosticLines returns the distinct error-like lines of b, normalized by
// trimming surrounding whitespace. Tests use it to prove a reduction kept
// every diagnostic the raw output carried.
func DiagnosticLines(b []byte) []string {
	var out []string
	seen := map[string]bool{}
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		if !isDiagnostic(line) {
			continue
		}
		s := strings.TrimSpace(string(line))
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

var (
	// mavenRawDiag matches "[ERROR] /path/File.java:[12,34] message".
	mavenRawDiag = lazyre.New(`^\[ERROR\]\s+(.+?):\[(\d+),(\d+)\]\s*(.*)$`)
	// mavenRawSummary matches "[ERROR] 2 errors" or "[ERROR] 1 error".
	mavenRawSummary = lazyre.New(`^\[ERROR\]\s+(\d+\s+errors?)\s*$`)
	// mavenViewDiag matches the reducer's "  file:12:34: error: message" and
	// the folded "  file:12-14: error: message  (×3) [col 34] [step 1]".
	mavenViewDiag = lazyre.New(`^\s+(.+?):(\d+)(?:-(\d+))?(?::(\d+))?: error: (.*?)(?:  \(×(\d+)\))?(?: \[col (\d+)\])?(?: \[step (\d+)\])?$`)
)

// mavenFacts reads the diagnostics a maven output carries, in the normalized
// form the reducer prints: findings with file, line, column and message,
// their symbol and location notes, the summary count, the failed goal, the
// compilation block header and any other kept error line. [INFO] progress and
// Maven's advice footer are not diagnostics; warnings are checked by
// mavenWarningFacts.
func mavenFacts(raw []byte, rawSide bool) (map[string]bool, int) {
	text := ansiColor.ReplaceAllString(string(raw), "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	facts := map[string]bool{}
	findings := 0
	last := ""
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if rawSide {
			if m := mavenRawDiag.FindStringSubmatch(line); m != nil {
				key := m[1] + ":" + m[2] + ":" + m[3] + ": error: " + strings.TrimSpace(m[4])
				facts[key] = true
				last = key
				findings++
				continue
			}
			t := strings.TrimSpace(line)
			if v, ok := strings.CutPrefix(t, "[INFO] "); ok && isMavenVerdict(v) {
				facts["verdict|"+v] = true
				continue
			}
			rest, ok := strings.CutPrefix(t, "[ERROR]")
			if !ok {
				if t != "" && !strings.HasPrefix(t, "[INFO]") && !strings.HasPrefix(t, "[WARNING]") {
					facts["line|"+t] = true
				}
				continue
			}
			body := strings.TrimSpace(rest)
			switch {
			case body == "":
			case strings.HasPrefix(body, "symbol:") || strings.HasPrefix(body, "location:"):
				if last != "" {
					facts[last+"\x00"+body] = true
				}
			case mavenRawSummary.MatchString(t):
				if m := mavenRawSummary.FindStringSubmatch(t); m != nil {
					facts["summary|"+m[1]] = true
				}
			case strings.Contains(body, "COMPILATION ERROR"):
				facts["compile"] = true
			case strings.HasPrefix(body, "Failed to execute goal"):
				facts["goal|"+body] = true
			case strings.HasPrefix(body, "To see the full stack trace"),
				strings.HasPrefix(body, "Re-run Maven using"),
				strings.HasPrefix(body, "For more information about this error"),
				strings.HasPrefix(body, "-> [Help"), strings.HasPrefix(body, "[Help"):
			default:
				facts["line|"+body] = true
			}
			continue
		}
		if m := mavenViewDiag.FindStringSubmatch(line); m != nil {
			file, first, lastLine := m[1], m[2], m[3]
			col := m[4]
			if col == "" {
				col = m[7]
			}
			msg := m[5]
			count := 1
			if m[6] != "" {
				count, _ = strconv.Atoi(m[6])
			}
			if lastLine == "" {
				lastLine = first
			}
			step := 1
			if m[8] != "" {
				step, _ = strconv.Atoi(m[8])
			}
			a, errA := strconv.Atoi(first)
			z, errZ := strconv.Atoi(lastLine)
			if errA != nil || errZ != nil || col == "" || count < 1 || step < 1 || z < a || (count > 1 && ((z-a)%step != 0 || (z-a)/step != count-1)) {
				return nil, 0
			}
			for j := 0; j < count; j++ {
				key := file + ":" + strconv.Itoa(a+j*step) + ":" + col + ": error: " + msg
				facts[key] = true
				last = key
				findings++
			}
			continue
		}
		t := strings.TrimSpace(line)
		switch {
		case t == "":
		case strings.HasPrefix(t, "symbol:") || strings.HasPrefix(t, "location:"):
			if last != "" {
				facts[last+"\x00"+t] = true
			}
		case mavenRawSummary.MatchString("[ERROR] " + t):
			facts["summary|"+t] = true
		case isMavenVerdict(t):
			facts["verdict|"+t] = true
		case t == "compilation failed":
			facts["compile"] = true
		case strings.HasPrefix(t, "Failed to execute goal"):
			facts["goal|"+t] = true
		default:
			facts["line|"+t] = true
		}
	}
	return facts, findings
}

// isMavenVerdict reports whether a line is Maven's build verdict.
func isMavenVerdict(t string) bool {
	return t == "BUILD FAILURE" || t == "BUILD SUCCESS"
}

var (
	mavenSourceWarning = lazyre.New(`^\[WARNING\]\s+.*\.(java|kt|scala|groovy):`)
	mavenSkipWarning   = lazyre.New(`^\[WARNING\].*\b(Skipped: [1-9]|Tests skipped)`)
	mavenWarningCount  = lazyre.New(`^\[INFO\]\s+\d+\s+warnings?\s*$`)
	mavenWarningRepeat = lazyre.New(`^(\[WARNING\].*?)  \(×(\d+)\)$`)
	mavenOtherWarnings = lazyre.New(`^\[(\d+) other Maven warning lines omitted\]$`)
)

// mavenWarningFacts splits maven text into its warning entries with their
// counts and the remaining lines. An entry is a compiler warning or a skipped
// test count with the indented lines under it. other counts the warning lines
// that are not entries: on the raw side each one, on the view side the number
// the view states.
func mavenWarningFacts(raw []byte, rawSide bool) (entries map[string]int, other int, rest []byte) {
	text := ansiColor.ReplaceAllString(string(raw), "")
	entries = map[string]int{}
	var kept []string
	entry, times, inBlock := "", 0, false
	flush := func() {
		if entry != "" {
			entries[entry] += times
		}
		entry = ""
	}
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		body, ok := strings.CutPrefix(t, "[WARNING]")
		if !ok {
			flush()
			if m := mavenOtherWarnings.FindStringSubmatch(t); m != nil && !rawSide {
				n, _ := strconv.Atoi(m[1])
				other += n
				continue
			}
			if mavenWarningCount.MatchString(t) || !strings.HasPrefix(t, "[INFO] --") {
				inBlock = false
			}
			kept = append(kept, line)
			continue
		}
		msg := strings.TrimSpace(body)
		indented := strings.HasPrefix(body, "   ") || strings.HasPrefix(body, " \t")
		if msg == "" {
			flush()
			continue
		}
		if entry != "" && (indented || strings.HasPrefix(msg, "symbol:") || strings.HasPrefix(msg, "location:")) {
			entry += "\n" + t
			continue
		}
		flush()
		n := 1
		if m := mavenWarningRepeat.FindStringSubmatch(t); m != nil && !rawSide {
			t = m[1]
			n, _ = strconv.Atoi(m[2])
		}
		header := strings.HasPrefix(msg, "COMPILATION WARNING")
		// A view holds only entries, so each of its warning lines is one.
		if !rawSide || header || inBlock || mavenSourceWarning.MatchString(t) || mavenSkipWarning.MatchString(t) {
			entry, times = t, n
			inBlock = inBlock || header
		} else {
			other++
		}
	}
	flush()
	return entries, other, []byte(strings.Join(kept, "\n"))
}

// SameMaven verifies a maven reducer view against the maven output. Both
// sides are reduced to the same facts, folded line ranges are expanded, and
// every fact the view left out is rejected. Compiler warnings must appear as
// often as they were printed, and the omitted warning count must be exact.
func SameMaven(raw, view []byte) bool {
	if len(raw) == 0 || len(view) == 0 {
		return false
	}
	wantWarnings, wantOther, raw := mavenWarningFacts(raw, true)
	gotWarnings, gotOther, view := mavenWarningFacts(view, false)
	if wantOther != gotOther || !maps.Equal(wantWarnings, gotWarnings) {
		return false
	}
	want, findings := mavenFacts(raw, true)
	if findings == 0 {
		return false
	}
	got, _ := mavenFacts(view, false)
	// A view may state the build verdict, but only the one the output states.
	for _, verdict := range []string{"verdict|BUILD FAILURE", "verdict|BUILD SUCCESS"} {
		if got[verdict] && !want[verdict] {
			return false
		}
		delete(got, verdict)
		delete(want, verdict)
	}
	if len(want) != len(got) {
		return false
	}
	for fact := range got {
		if !want[fact] {
			return false
		}
	}
	return true
}

var (
	// mypyViewDiag matches one mypy finding line, including the compact
	// comma-separated position list a folded view prints.
	mypyViewDiag = lazyre.New(`^(.+?:)(\d+(?::\d+)*(?:,\d+(?::\d+)*)*): (error|note|warning): (.*)$`)
	// mypyRawDiag matches a single unfurled mypy diagnostic line.
	mypyRawDiag = lazyre.New(`^(.+?):(\d+(?::\d+)*): (error|note|warning): (.*)$`)
	mypySummary = lazyre.New(`^(Found \d+ errors? in |Success: )`)
	mypyCaret   = lazyre.New(`^\s+\^[~^]*\s*$`)
	mypyCode    = lazyre.New(`^(.*\S)\s+(\[[a-z0-9-]+\])$`)
	ansiColor   = lazyre.New("\x1b\\[[0-9;]*m")
)

type mypyLine struct {
	text    string
	finding bool
}

// mypyPretty consumes the wrapped continuation and source echo of one --pretty
// finding, exactly like mypy's own pretty printer emits it.
func mypyPretty(lines []string) (wrapped []string, used int) {
	for i, line := range lines {
		if strings.HasPrefix(line, "    ") {
			if i+1 < len(lines) && mypyCaret.MatchString(lines[i+1]) {
				return wrapped, i + 2
			}
			break
		}
		if line == "" || line[0] == ' ' || mypyRawDiag.MatchString(line) || mypySummary.MatchString(line) {
			break
		}
		wrapped = append(wrapped, strings.TrimSpace(line))
	}
	return nil, 0
}

func mypyInputLines(raw []byte) []string {
	text := ansiColor.ReplaceAllString(string(raw), "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

func mypyRawUnits(raw []byte) []mypyLine {
	lines := mypyInputLines(raw)
	var out []mypyLine
	for i := 0; i < len(lines); i++ {
		m := mypyRawDiag.FindStringSubmatch(lines[i])
		if m == nil {
			out = append(out, mypyLine{text: lines[i]})
			continue
		}
		msg := m[4]
		if wrapped, used := mypyPretty(lines[i+1:]); used > 0 {
			msg = strings.Join(append([]string{strings.TrimRight(msg, " ")}, wrapped...), " ")
			msg = mypyCode.ReplaceAllString(msg, "$1  $2")
			i += used
		}
		out = append(out, mypyLine{text: m[1] + ":" + m[2] + ": " + m[3] + ": " + msg, finding: true})
	}
	return out
}

// mypyExcerpt matches a source excerpt a view writes under a finding.
var mypyExcerpt = lazyre.New(`^      (\d+|@) \| (.*)$`)

// mypyPosition is one position of a finding line in a view.
type mypyPosition struct {
	text string // the unfolded finding
	line string // its source line number
}

// mypyEchoes returns the source lines --pretty echoed, by the finding each one
// was printed under. A finding printed twice has two.
func mypyEchoes(raw []byte) map[string][]string {
	lines := mypyInputLines(raw)
	echoes := map[string][]string{}
	for i := 0; i < len(lines); i++ {
		m := mypyRawDiag.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		wrapped, used := mypyPretty(lines[i+1:])
		if used == 0 {
			continue
		}
		msg := strings.Join(append([]string{strings.TrimRight(m[4], " ")}, wrapped...), " ")
		key := m[1] + ":" + m[2] + ": " + m[3] + ": " + mypyCode.ReplaceAllString(msg, "$1  $2")
		i += used
		echoes[key] = append(echoes[key], strings.TrimPrefix(lines[i-1], "    "))
	}
	return echoes
}

// takeEcho uses up the echoes an excerpt stands for: one under a position on
// the numbered line, or for "@" one under every position.
func takeEcho(echoes map[string][]string, under []mypyPosition, number, source string) bool {
	taken := false
	for _, p := range under {
		if number != "@" && p.line != number {
			continue
		}
		i := slices.Index(echoes[p.text], source)
		if i < 0 {
			if number == "@" {
				return false
			}
			continue
		}
		echoes[p.text] = slices.Delete(echoes[p.text], i, i+1)
		if number != "@" {
			return true
		}
		taken = true
	}
	return taken
}

// mypyViewUnits expands a view. An excerpt that repeats the source line echoed
// under the finding above it is not a finding and is skipped; any other one
// stays and fails the comparison.
func mypyViewUnits(view []byte, echoes map[string][]string) []mypyLine {
	var out []mypyLine
	var under []mypyPosition // the finding line the excerpts belong to
	for _, line := range mypyInputLines(view) {
		if x := mypyExcerpt.FindStringSubmatch(line); x != nil && takeEcho(echoes, under, x[1], x[2]) {
			continue
		}
		m := mypyViewDiag.FindStringSubmatch(line)
		if m == nil {
			under = nil
			out = append(out, mypyLine{text: line})
			continue
		}
		under = nil
		for _, pos := range strings.Split(m[2], ",") {
			text := m[1] + pos + ": " + m[3] + ": " + m[4]
			number, _, _ := strings.Cut(pos, ":")
			under = append(under, mypyPosition{text, number})
			out = append(out, mypyLine{text: text, finding: true})
		}
	}
	return out
}

// SameMypy verifies a compact mypy view against the text mypy printed. It
// expands every folded position list and rejoins --pretty wrapped messages, so
// a dropped, changed or invented finding is rejected.
func SameMypy(raw, view []byte) bool {
	if len(raw) == 0 || len(view) == 0 {
		return false
	}
	a, b := mypyRawUnits(raw), mypyViewUnits(view, mypyEchoes(raw))
	if len(a) != len(b) {
		return false
	}
	counts := map[mypyLine]int{}
	findings := 0
	for _, l := range a {
		counts[l]++
		if l.finding {
			findings++
		}
	}
	if findings == 0 {
		return false
	}
	for _, l := range b {
		if counts[l] == 0 {
			return false
		}
		counts[l]--
	}
	for _, n := range counts {
		if n != 0 {
			return false
		}
	}
	return true
}
