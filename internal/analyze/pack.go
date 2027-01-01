package analyze

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/condense"
	"tokensaver/internal/guard"
)

const packPrefix = "[tokensaver pack "

func packHeader(text, version string) string {
	sum := sha256.Sum256([]byte(text))
	return fmt.Sprintf("%s%s %d %s]", packPrefix, version, len(text), base64.RawURLEncoding.EncodeToString(sum[:]))
}

// PackText adds an integrity check only when a reversible view wins after
// framing. Reserve the prefix so a literal cannot be decoded a second time.
func PackText(text, keep string, radius int) (string, error) {
	if keep == "" {
		return PackKeeping(text, nil, radius)
	}
	return PackKeeping(text, []string{keep}, radius)
}

// PackKeeping keeps every requested literal and its neighbors verbatim.
// Missing terms fail the entire request, including on short raw inputs.
func PackKeeping(text string, keep []string, radius int) (string, error) {
	return PackForPage(text, keep, radius, 200)
}

// PackForPage uses the caller's line budget to avoid trading a short
// repeat stream for a table requiring more round trips. The caller
// still enforces hard character and line limits on each response.
func PackForPage(text string, keep []string, radius, pageLines int) (string, error) {
	if radius < 0 || radius > 20 || len(keep) == 0 && radius != 0 || len(keep) > 8 {
		return "", errors.New("use up to eight literals and 0–20 lines of context")
	}
	if len(text) > condense.LosslessCeiling {
		return "", condense.ErrLosslessCeiling
	}
	if strings.HasPrefix(text, packPrefix) {
		return "", errors.New("input already begins with a reserved tokensaver pack header")
	}
	for _, term := range keep {
		if term == "" || len(term) > 512 || strings.ContainsAny(term, "\r\n\x00") || !utf8.ValidString(term) {
			return "", errors.New("use a nonempty single-line literal up to 512 bytes")
		}
		if !strings.Contains(text, term) {
			return "", errors.New("requested literal does not occur in input")
		}
	}
	body, version := packSeries(text, keep, radius, max(pageLines, 1))
	if body == "" {
		return text, nil
	}
	packed := packHeader(text, version) + "\n" + body
	if len(packed)+128 >= len(text) || estimate(packed) >= estimate(text) {
		return text, nil
	}
	return packed, nil
}

// UnpackText accepts a complete packed stream or the unchanged literal.
// The digest detects accidental damage, not authenticity.
func UnpackText(text string) (string, error) {
	if len(text) > condense.LosslessCeiling {
		return "", condense.ErrLosslessCeiling
	}
	if !strings.HasPrefix(text, packPrefix) {
		return text, nil
	}

	header, body, lf := strings.Cut(text, "\n")
	invalid := errors.New("invalid or damaged packed text")
	if !lf || len(header) > 96 {
		return "", invalid
	}
	version, rest, _ := strings.Cut(strings.TrimPrefix(header, packPrefix), " ")
	if version != "v1" && version != "v2" && version != "v3" {
		return "", invalid
	}
	size, _, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(size)
	if err != nil || n <= len(text) || n > condense.LosslessCeiling {
		return "", invalid
	}
	var decoded string
	var ok bool
	if version == "v3" {
		decoded, ok = guard.ExpandCycles(body, n)
	} else {
		decoded, ok = guard.ExpandPacked(body, n, version == "v2")
	}
	if !ok || len(decoded) != n || packHeader(decoded, version) != header {
		return "", invalid
	}
	return decoded, nil
}

// ConsoleSeries is for human inspection of combined command output. Keep
// diagnostics literal, and allow room for the recall hint in both budgets.
// The caller must still require working recall before emitting the result.
func ConsoleSeries(raw, normal []byte) (string, bool) {
	return consoleReport(raw, normal, "", false)
}

// ConsoleReport may also share identical file reports after the corresponding
// analyzer recognized a supported format and the same byte checks pass.
func ConsoleReport(raw, normal []byte, kind string) (string, bool) {
	return consoleReport(raw, normal, kind, true)
}
func consoleReport(raw, normal []byte, kind string, templates bool) (string, bool) {
	if len(raw) < 1024 || len(raw) > condense.LosslessCeiling || len(normal) < 512 || !utf8.Valid(raw) {
		return "", false
	}
	source := string(raw)
	if strings.Contains(source, guard.CyclePrefix) || strings.Contains(source, tablePrefix) || !strings.HasSuffix(source, "\n") || strings.ContainsFunc(source, func(r rune) bool { return r < 32 && r != '\n' && r != '\t' || r == 127 }) {
		return "", false
	}
	if strings.Contains(source, "[repeat ") || strings.Contains(source, "⟨") || strings.Count(source, "\n") >= 100000 {
		return "", false
	}
	lines := strings.Split(strings.TrimSuffix(source, "\n"), "\n")
	rows := protectedRows(source, lines, nil)
	parts := rows.compact(guard.MaxSeriesWidth, true)
	view := checkedBody(source, lines, parts.lines)
	view, _ = bestColumns(source, rows, parts, view, 0, templates)
	var grouped string
	switch kind {
	case "eslint", "tsc":
		grouped = groupFindings(source, string(normal), kind)
	case "git-log":
		grouped = commitSeries(source)
	}
	if grouped != "" && (view == "" || len(grouped) < len(view) && estimate(grouped) < estimate(view)) {
		view = grouped
	}
	if view == "" || len(view)+128 >= min(len(raw), len(normal))*3/4 {
		return "", false
	}
	cost := estimate(view) + 48
	if cost >= estimate(source)*3/4 || cost >= estimate(string(normal))*3/4 {
		return "", false
	}
	return view, true
}

// Protect intervals before either pass. The second pass sees each compacted
// block as one element. No such block can intersect a retained interval.
func literalWindows(lines, keep []string, radius int) []bool {
	if len(keep) == 0 {
		return nil
	}
	kept := make([]bool, len(lines))
	for i, line := range lines {
		for _, term := range keep {
			if strings.Contains(line, term) {
				for j := max(i-radius, 0); j <= min(i+radius, len(lines)-1); j++ {
					kept[j] = true
				}
				break
			}
		}
	}
	return kept
}

type rowSet struct {
	lines []string
	keep  []bool
}

// Keep the mask aligned when a run becomes one multiline element.
func (rows rowSet) compact(width int, steps bool) rowSet {
	if rows.keep == nil {
		parts, _ := compactRuns(rows.lines, width, steps)
		return rowSet{lines: parts}
	}
	var parts []string
	mask := make([]bool, len(rows.lines))
	start := 0
	flush := func(end int) {
		if start < end {
			group, _ := compactRuns(rows.lines[start:end], width, steps)
			parts = append(parts, group...)
		}
	}
	for i, keepRow := range rows.keep {
		if keepRow {
			flush(i)
			mask[len(parts)] = true
			parts = append(parts, rows.lines[i])
			start = i + 1
		}
	}
	flush(len(rows.lines))
	return rowSet{lines: parts, keep: mask[:len(parts)]}
}

func checkedBody(text string, lines, parts []string) string {
	if len(parts) == len(lines) {
		return ""
	}
	body := strings.Join(parts, "\n")
	if strings.HasSuffix(text, "\n") {
		body += "\n"
	}
	if len(body)+48 >= len(text) || estimate(body) >= estimate(text) || !guard.ExactSeries(text, body) {
		return ""
	}
	return body
}

// Keep the established six-line, repeat-only format for unframed analyzers.
// Explicit pack requests can use wider blocks and a versioned column form.
func packSeries(text string, keep []string, radius, pageLines int) (string, string) {
	if len(text) < 256 || strings.Contains(text, "[repeat ") || strings.Contains(text, "⟨") ||
		strings.ContainsAny(text, "\x00\x1b") || strings.Count(text, "\n") >= 100000 {
		return "", ""
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	rows := rowSet{lines, literalWindows(lines, keep, radius)}
	parts := rows.compact(6, true)
	body := checkedBody(text, lines, parts.lines)
	if pageLines == 0 {
		return body, "v1"
	}
	// A wider template can consume many short runs. Require it to beat
	// those runs as a whole, including their range markers.
	const firstWideRun = 4 * (6 + 1) // four copies of a block wider than six lines
	if len(lines) >= firstWideRun && (body == "" || len(body) > len(text)/8) {
		wide := rows.compact(guard.MaxSeriesWidth, true)
		if len(wide.lines) != len(parts.lines) {
			other := checkedBody(text, lines, wide.lines)
			if other != "" && (body == "" || len(other) < len(body) && estimate(other) < estimate(body)) {
				parts, body = wide, other
			}
		}
	}
	return bestColumns(text, rows, parts, body, pageLines, false)
}

// A table can span several short runs or sit beside a much longer one.
// Try both layouts when there is room to improve. Encoded runs stay
// atomic, and literal windows retain their full radius on either side.
func bestColumns(text string, original, parts rowSet, body string, pageLines int, templates bool) (string, string) {
	version := "v1"
	if !strings.HasSuffix(text, "\n") || !tableEligible(text) {
		return body, version
	}
	// Console runs already mask diagnostics. Explicit packing allows
	// repeated diagnostics in ranges but never turns them into columns.
	diagnosticsMasked := pageLines == 0
	danger := !diagnosticsMasked && guard.HasDiagnostic([]byte(text))
	protected := func(s string) bool {
		return !diagnosticsMasked && (sensitiveLog.MatchString(s) || danger && guard.HasDiagnostic([]byte(s)))
	}
	consider := func(table, kind string) {
		if table == "" || len(table)+48 >= len(text) {
			return
		}
		if body != "" {
			if len(table) >= len(body) || estimate(table) >= estimate(body) {
				return
			}
			// A framed stream adds a header. On multiple pages each
			// response also has a one-line cursor or end marker.
			if pageLines > 0 && packPages(table, pageLines) > packPages(body, pageLines) {
				return
			}
		}
		body, version = table, kind
	}
	if len(parts.lines) != len(original.lines) {
		if view, ok := renderColumns(text, parts, protected, templates); ok {
			consider(view, "v2")
		}
	}
	if body == "" || len(body) > len(text)/8 || templates && version == "v2" {
		if view, ok := renderColumns(text, original, protected, templates); ok {
			consider(view, "v2")
		}
	}
	if body == "" || len(body) > len(text)/8 || templates && version == "v2" {
		consider(renderCycles(text, original, protected), "v3")
	}
	return body, version
}

// Table candidates and their alternative bodies always end in a newline.
func packPages(body string, lines int) int {
	n := strings.Count(body, "\n") + 1
	if n <= lines {
		return 1
	}
	return 1 + (n-1)/max(1, lines-1)
}
