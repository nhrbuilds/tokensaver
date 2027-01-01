package analyze

import (
	"encoding/json"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planFlake8 recognizes flake8 and parses its text output. Flake8's own text is
// compact ("path:row:col: CODE message") and its --format json is not a real
// formatter, so no flag is injected and the console output stays the recall
// source.
func planFlake8(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "flake8" {
		return Plan{}, false
	}
	return Plan{Name: "flake8", Argv: argv, Reduce: reduceFlake8}, true
}

// flake8Issue matches "path:row:col: X123 message".
var flake8Issue = lazyre.New(`(?m)^(.+?):(\d+):(\d+): ([A-Z]\d{2,4}) (.*)$`)

// reduceFlake8 parses flake8's text. Every issue keeps its file:row:col, its
// code and its message; identical issues fold into one line naming the line
// range and the count.
func reduceFlake8(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !flake8Issue.MatchString(text) {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse: func(line string) (diag, bool) {
			m := flake8Issue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			return diag{file: m[1], line: row, col: col, sev: "error", code: m[4], msg: m[5]}, true
		},
	})
}

// planPylint recognizes pylint and parses its text output. Pylint's text form
// is a compact "path:row:col: C0114: message (symbol)" and its JSON form is
// several times larger, so the text is parsed directly and the console output
// stays the recall source.
func planPylint(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "pylint" {
		return Plan{}, false
	}
	// A user-chosen output format is honored; its reducer handles the JSON.
	if hasFlag(argv, "--output-format", "--output-format=json") {
		return Plan{Name: "pylint", Argv: argv, Reduce: reducePylintJSON}, true
	}
	return Plan{Name: "pylint", Argv: argv, Reduce: reducePylint}, true
}

// pylintIssue matches "path:row:col: C0114: message (symbol)".
var pylintIssue = lazyre.New(`(?m)^(.+?):(\d+):(\d+): ([A-Z]\d{4}): (.*?)(?:\s+\(([a-z0-9-]+)\))?$`)

// reducePylint parses pylint's text. Every issue keeps its file:row:col, its
// code and its message; repeats fold into one line naming the range and count.
// The module headers and the rating footer are kept, because they carry the
// run's structure and outcome.
func reducePylint(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !pylintIssue.MatchString(text) {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse: func(line string) (diag, bool) {
			m := pylintIssue.FindStringSubmatch(line)
			if m == nil {
				return diag{}, false
			}
			row, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			return diag{file: m[1], line: row, col: col, sev: "error", code: m[4], msg: m[5]}, true
		},
		noise: func(string) bool { return false },
	})
}

// pylintReport is one entry of "pylint --output-format json".
type pylintReport struct {
	Type      string `json:"type"`
	Module    string `json:"module"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	Symbol    string `json:"symbol"`
	Message   string `json:"message"`
	MessageID string `json:"message-id"`
}

// reducePylintJSON parses pylint's JSON report, for the case the user asked for
// JSON. Every issue keeps its file:line:col, message-id and message.
func reducePylintJSON(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '[' {
		return Result{}
	}
	var issues []pylintReport
	if json.Unmarshal(v, &issues) != nil {
		return Result{}
	}
	saw := false
	for _, i := range issues {
		if i.MessageID != "" || i.Symbol != "" {
			saw = true
			break
		}
	}
	if !saw {
		return Result{}
	}
	var b strings.Builder
	b.WriteString("pylint: ")
	b.WriteString(strconv.Itoa(len(issues)))
	b.WriteString(" issue(s)\n")
	for _, i := range issues {
		loc := i.Path
		if loc == "" {
			loc = i.Module
		}
		if i.Line > 0 {
			loc += ":" + strconv.Itoa(i.Line) + ":" + strconv.Itoa(i.Column)
		}
		msg := i.Message
		if i.Symbol != "" {
			msg += " (" + i.Symbol + ")"
		}
		b.WriteString("  ")
		b.WriteString(loc)
		b.WriteString(": ")
		b.WriteString(i.MessageID)
		b.WriteString(": ")
		b.WriteString(msg)
		b.WriteByte('\n')
	}
	return Result{Text: strings.TrimRight(b.String(), "\n"), Cut: len(issues) > 1}
}

// planRubocop recognizes rubocop and parses its text output. Rubocop's text is
// "path:row:col: C: [Correctable] Cop/Name: message" with the offending source
// and a caret line under each issue; the JSON form is far larger, so the text
// is parsed and the console output stays the recall source.
func planRubocop(argv []string) (Plan, bool) {
	name := baseName(argv[0])
	if name != "rubocop" {
		return Plan{}, false
	}
	// A user-chosen format is honored; the JSON reducer handles it.
	if hasFlag(argv, "--format", "-f", "--format=json") {
		return Plan{Name: "rubocop", Argv: argv, Reduce: reduceRubocopJSON}, true
	}
	return Plan{Name: "rubocop", Argv: argv, Reduce: reduceRubocop}, true
}

// rubocopIssue matches "path:row:col: S: [Correctable] Cop/Name: message" and
// the same without a cop name.
var rubocopIssue = lazyre.New(`(?m)^(.+?):(\d+):(\d+): ([A-Z]): (?:\[Correctable\] )?(?:([A-Za-z]+/[A-Za-z0-9]+): )?(.*)$`)

// rubocopSummary matches "N files inspected, M offenses detected …".
var rubocopSummary = lazyre.New(`(?m)^\d+ files? inspected`)

// reduceRubocop parses rubocop's text. Every offense keeps its file:row:col,
// its severity, message and echoed source line; the caret art is dropped, and the "N files inspected" summary is kept.
func reduceRubocop(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !rubocopIssue.MatchString(text) {
		return Result{}
	}
	var out []string
	index := map[string]*foldSpan{}
	spans := map[int]*foldSpan{} // by position in out, rendered at the end
	// owner and block collect the lines under the current diagnostic.
	var owner *foldSpan
	var block []excerptLine
	at := 0
	closeBlock := func() {
		if owner != nil {
			owner.src.add(at, block)
		}
		owner, block = nil, nil
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := rubocopIssue.FindStringSubmatch(line); m != nil {
			row, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			sev := rubocopSeverity(m[4])
			code := m[5]
			msg := m[6]
			d := diag{file: m[1], line: row, col: col, sev: sev, code: code, msg: msg}
			k := d.key()
			closeBlock()
			at = row
			if s := index[k]; s != nil && s.extend(d) {
				owner = s
			} else {
				s = &foldSpan{d: d, first: row, last: row, count: 1}
				index[k] = s
				spans[len(out)] = s
				owner = s
				out = append(out, "")
			}
			// A source echo is one line with its caret art under it. Without
			// the caret the next line is a message and is kept as it is.
			if i+2 < len(lines) && rubocopCaretArt(lines[i+2]) {
				block = append(block, excerptLine{at, " " + strings.TrimRight(lines[i+1], " \t\r")})
				i += 2
			}
			continue
		}
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		closeBlock()
		if rubocopSummary.MatchString(line) || strings.HasPrefix(t, "Inspecting ") ||
			strings.HasPrefix(t, "Offenses:") || strings.HasPrefix(t, "== ") {
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	closeBlock()
	for i, s := range spans {
		out[i] = s.render()
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// rubocopCaretArt reports whether a line is only carets and spaces, the art
// rubocop prints under an offending source line.
func rubocopCaretArt(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && strings.Trim(t, "^") == ""
}

// rubocopSeverity maps rubocop's single-letter severity to a word.
func rubocopSeverity(letter string) string {
	switch letter {
	case "C":
		return "convention"
	case "W":
		return "warning"
	case "E":
		return "error"
	case "F":
		return "fatal"
	}
	return "convention"
}

// rubocopReport is one entry of "rubocop --format json".
type rubocopReport struct {
	Files []struct {
		Path     string `json:"path"`
		Offenses []struct {
			Severity string `json:"severity"`
			Message  string `json:"message"`
			CopName  string `json:"cop_name"`
			Location struct {
				StartLine int `json:"start_line"`
				Line      int `json:"line"`
				Column    int `json:"column"`
			} `json:"location"`
		} `json:"offenses"`
	} `json:"files"`
	Summary struct {
		OffenseCount int `json:"offense_count"`
	} `json:"summary"`
}

// reduceRubocopJSON parses rubocop's JSON report, for the case the user asked
// for JSON. Every offense keeps its file:line:col, cop and message.
func reduceRubocopJSON(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '{' {
		return Result{}
	}
	var rep rubocopReport
	if json.Unmarshal(v, &rep) != nil {
		return Result{}
	}
	n := 0
	for _, f := range rep.Files {
		n += len(f.Offenses)
	}
	if n == 0 {
		return Result{}
	}
	var b strings.Builder
	b.WriteString("rubocop: ")
	b.WriteString(strconv.Itoa(n))
	b.WriteString(" offense(s)\n")
	for _, f := range rep.Files {
		for _, o := range f.Offenses {
			ln := o.Location.StartLine
			if ln == 0 {
				ln = o.Location.Line
			}
			loc := f.Path + ":" + strconv.Itoa(ln)
			if o.Location.Column > 0 {
				loc += ":" + strconv.Itoa(o.Location.Column)
			}
			// The JSON message already carries the cop name as a prefix, so
			// it is not repeated.
			msg := o.Message
			if o.CopName != "" {
				msg = strings.TrimPrefix(msg, o.CopName+": ")
			}
			b.WriteString("  ")
			b.WriteString(loc)
			b.WriteString(": ")
			b.WriteString(o.Severity)
			b.WriteString(": ")
			b.WriteString(o.CopName)
			b.WriteString(": ")
			b.WriteString(msg)
			b.WriteByte('\n')
		}
	}
	return Result{Text: strings.TrimRight(b.String(), "\n"), Cut: true}
}
