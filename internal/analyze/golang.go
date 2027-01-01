package analyze

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planStaticcheck recognizes staticcheck and parses its text output. No flag
// is injected: staticcheck's text form is compact ("file:line:col: message
// (CODE)") and its JSON form is larger, so the text is both smaller and what
// the reader expects to see in recall.
func planStaticcheck(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "staticcheck" {
		return Plan{}, false
	}
	// A user-chosen format is honored.
	if hasFlag(argv, "-f", "--format") {
		return Plan{Name: "staticcheck", Argv: argv, Reduce: reduceStaticcheckJSON}, true
	}
	return Plan{Name: "staticcheck", Argv: argv, Reduce: reduceStaticcheckText}, true
}

// staticcheckText matches "a.go:6:13: message (SA5009)" and the form without a
// code: "a.go:7:6: declared and not used (compile)".
var staticcheckText = lazyre.New(`(?m)^(.+?):(\d+):(\d+): (.+?)(?:\s+\(([A-Za-z]+\d+)\))?$`)

// reduceStaticcheckText parses staticcheck's text output. Every issue keeps
// its file:line:col, code and message.
func reduceStaticcheckText(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !staticcheckText.MatchString(text) {
		return Result{}
	}

	var out []string
	index := map[string]*foldSpan{}
	pointers := map[string]int{}

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := staticcheckText.FindStringSubmatch(line)
		if m == nil {
			if strings.TrimSpace(line) == "" {
				continue
			}
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		lineNo, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		code := m[5]
		if code == "" {
			code = "issue"
		}
		d := diag{file: m[1], line: lineNo, col: col, sev: "error", code: code, msg: m[4]}
		k := d.key()
		alone := continued(lines[i+1:], staticcheckText.MatchString, nil)
		if s := index[k]; !alone && s != nil && s.extend(d) {
			out[pointers[k]] = s.render()
			continue
		}
		s := &foldSpan{d: d, first: lineNo, last: lineNo, count: 1}
		if !alone {
			index[k], pointers[k] = s, len(out)
		}
		out = append(out, s.render())
	}

	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.TrimRight(strings.Join(out, "\n"), "\n"), Cut: true}
}

// staticcheckIssue is one line of "staticcheck -f json".
type staticcheckIssue struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Location struct {
		File   string `json:"file"`
		Line   int    `json:"line"`
		Column int    `json:"column"`
	} `json:"location"`
	Message string `json:"message"`
}

// reduceStaticcheckJSON parses staticcheck's JSON lines. Every issue keeps
// its file:line:col, code and message.
func reduceStaticcheckJSON(raw []byte) Result {
	var issues []staticcheckIssue
	saw := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var issue staticcheckIssue
		if json.Unmarshal([]byte(line), &issue) != nil {
			continue
		}
		if issue.Message == "" {
			continue
		}
		saw = true
		issues = append(issues, issue)
	}
	if !saw {
		return Result{}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "staticcheck: %d issue(s)\n", len(issues))
	for _, i := range issues {
		loc := i.Location.File
		if loc != "" {
			loc = fmt.Sprintf("%s:%d:%d", loc, i.Location.Line, i.Location.Column)
		}
		code := i.Code
		if code == "" {
			code = i.Severity
		}
		fmt.Fprintf(&b, "  %s: %s: %s", loc, code, i.Message)
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	return Result{Text: text, Cut: len(issues) > 1}
}

// planGolangciLint recognizes golangci-lint and asks for its JSON report.
// golangci-lint 2 writes the report to the path given by
// --output.json.path; "stdout" keeps it on the console.
func planGolangciLint(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "golangci-lint" {
		return Plan{}, false
	}
	// Only "run" produces diagnostics; version, linters, cache and config
	// do not take the output flag. A user-chosen output path is honored.
	if len(argv) < 2 || argv[1] != "run" || hasFlag(argv, "--output.json.path", "--out-format", "-o") {
		return Plan{}, false
	}
	out := insertArg(argv, 1, "--output.json.path=stdout")
	return Plan{Name: "golangci-lint", Argv: out, Reduce: reduceGolangciLintJSON}, true
}

// golangciReport is the subset of golangci-lint's JSON report this analyzer
// reads.
type golangciReport struct {
	Issues []golangciIssue `json:"Issues"`
}

type golangciIssue struct {
	FromLinter  string   `json:"FromLinter"`
	Text        string   `json:"Text"`
	Severity    string   `json:"Severity"`
	SourceLines []string `json:"SourceLines"`
	Pos         struct {
		Filename string `json:"Filename"`
		Offset   int    `json:"Offset"`
		Line     int    `json:"Line"`
		Column   int    `json:"Column"`
	} `json:"Pos"`
}

// reduceGolangciLintJSON parses a golangci-lint JSON report. Every issue keeps
// the linter that found it, its file:line and its text.
func reduceGolangciLintJSON(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '{' {
		return Result{}
	}
	if cleanGolangci(raw, v) {
		return noProblems("golangci-lint")
	}
	var rep golangciReport
	if json.Unmarshal(v, &rep) != nil {
		return Result{}
	}
	// Every golangci issue names the linter that produced it.
	saw := false
	for _, i := range rep.Issues {
		if i.FromLinter != "" {
			saw = true
			break
		}
	}
	if !saw {
		return Result{}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "golangci-lint: %d issue(s)\n", len(rep.Issues))
	for _, i := range rep.Issues {
		loc := i.Pos.Filename
		if loc != "" {
			loc = fmt.Sprintf("%s:%d:%d", loc, i.Pos.Line, i.Pos.Column)
		}
		text := strings.TrimSpace(i.Text)
		// A multi-line text carries the diagnostic's own detail; keep the
		// first line and drop the rest, which repeats it.
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			text = strings.TrimSpace(text[:nl])
		}
		fmt.Fprintf(&b, "  %s: %s: %s", loc, i.FromLinter, text)
		b.WriteByte('\n')
	}
	out := strings.TrimRight(b.String(), "\n")
	var all strings.Builder
	fmt.Fprintf(&all, "golangci-lint: %d issue(s)\n", len(rep.Issues))
	for _, i := range rep.Issues {
		fmt.Fprintf(&all, "  %s:%d:%d: %s: %s\n", i.Pos.Filename, i.Pos.Line, i.Pos.Column, i.FromLinter, strings.TrimSpace(i.Text))
	}
	return Result{Text: out, Cut: len(rep.Issues) > 1, Complete: strings.TrimRight(all.String(), "\n")}
}
