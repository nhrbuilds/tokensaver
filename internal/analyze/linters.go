package analyze

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// planRuff recognizes ruff and asks for its JSON report. ruff writes the JSON
// array to stdout and it is contiguous there.
func planRuff(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "ruff" {
		return Plan{}, false
	}
	// ruff only emits diagnostics for its check subcommand.
	if len(argv) < 2 || argv[1] != "check" {
		return Plan{}, false
	}
	// A user who chose an output format gets exactly that format back.
	if hasFlag(argv, "--output-format", "-o") {
		return Plan{}, false
	}
	out := insertArg(argv, 2, "--output-format=json")
	return Plan{Name: "ruff", Argv: out, Reduce: reduceRuff}, true
}

// ruffIssue is one entry of "ruff check --output-format json".
type ruffIssue struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Filename string `json:"filename"`
	Location struct {
		Row    int `json:"row"`
		Column int `json:"column"`
	} `json:"location"`
	EndLocation struct {
		Row int `json:"row"`
	} `json:"end_location"`
	Fix any `json:"fix"`
}

// reduceRuff parses a ruff JSON report and keeps every issue, collapsing
// identical (code, message) repeats into one line with the line range.
func reduceRuff(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '[' {
		return Result{}
	}
	if emptyReport(raw, v) {
		return noProblems("ruff")
	}
	var issues []ruffIssue
	if json.Unmarshal(v, &issues) != nil {
		return Result{}
	}
	// Every ruff issue carries a code; a foreign array would not.
	saw := false
	for _, i := range issues {
		if i.Code != "" {
			saw = true
			break
		}
	}
	if !saw {
		return Result{}
	}

	type group struct {
		file  string
		line  int
		last  int
		col   int
		code  string
		msg   string
		count int
	}
	var order []*group
	index := map[string]*group{}
	for _, i := range issues {
		key := i.Filename + "\x00" + i.Code + "\x00" + i.Message
		if g := index[key]; g != nil && i.Location.Column == g.col && i.Location.Row >= g.last && i.Location.Row <= g.last+1 {
			g.count++
			if i.Location.Row > g.last {
				g.last = i.Location.Row
			}
			if i.Location.Row < g.line {
				g.line = i.Location.Row
			}
			continue
		}
		g := &group{file: i.Filename, line: i.Location.Row, last: i.Location.Row, col: i.Location.Column, code: i.Code, msg: i.Message, count: 1}
		index[key] = g
		order = append(order, g)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "ruff: %d issue(s) in %d file(s)\n", len(issues), countRuffFiles(issues))
	for _, g := range order {
		loc := fmt.Sprintf("%s:%d:%d", g.file, g.line, g.col)
		if g.count > 1 {
			if g.line != g.last {
				loc = fmt.Sprintf("%s:%d-%d", g.file, g.line, g.last)
			} else {
				loc = fmt.Sprintf("%s:%d", g.file, g.line)
			}
		}
		fmt.Fprintf(&b, "  %s: %s  %s", loc, g.code, g.msg)
		if g.count > 1 {
			fmt.Fprintf(&b, "  (×%d) [col %d]", g.count, g.col)
		}
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	var all strings.Builder
	fmt.Fprintf(&all, "ruff: %d issue(s)\n", len(issues))
	for _, i := range issues {
		fmt.Fprintf(&all, "  %s:%d:%d: %s  %s\n", i.Filename, i.Location.Row, i.Location.Column, i.Code, i.Message)
	}
	return Result{Text: text, Cut: len(issues) > 1, Complete: strings.TrimRight(all.String(), "\n")}
}

func countRuffFiles(issues []ruffIssue) int {
	seen := map[string]bool{}
	for _, i := range issues {
		seen[i.Filename] = true
	}
	return len(seen)
}

// planShellcheck recognizes shellcheck (and "shellcheck" after a wrapper) and
// asks for its JSON report, which shellcheck writes to stdout contiguously.
func planShellcheck(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "shellcheck" {
		return Plan{}, false
	}
	// A user who chose a format gets exactly that format back.
	if hasFlag(argv, "--format", "-f") {
		return Plan{}, false
	}
	out := insertArg(argv, 1, "--format=json")
	return Plan{Name: "shellcheck", Argv: out, Reduce: reduceShellcheck}, true
}

// shellIssue is one entry of "shellcheck --format json".
type shellIssue struct {
	File      string `json:"file"`
	Line      int    `json:"line"`
	EndLine   int    `json:"endLine"`
	Column    int    `json:"column"`
	EndColumn int    `json:"endColumn"`
	Level     string `json:"level"`
	Code      int    `json:"code"`
	Message   string `json:"message"`
}

// reduceShellcheck parses a shellcheck JSON report and keeps every issue,
// collapsing identical (code, message) repeats.
func reduceShellcheck(raw []byte) Result {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '[' {
		return Result{}
	}
	if emptyReport(raw, v) {
		return noProblems("shellcheck")
	}
	var issues []shellIssue
	if json.Unmarshal(v, &issues) != nil {
		return Result{}
	}
	saw := false
	for _, i := range issues {
		if i.File != "" || i.Code != 0 {
			saw = true
			break
		}
	}
	if !saw {
		return Result{}
	}

	type group struct {
		file  string
		line  int
		last  int
		col   int
		level string
		code  int
		msg   string
		count int
	}
	var order []*group
	index := map[string]*group{}
	for _, i := range issues {
		key := i.File + "\x00" + strconv.Itoa(i.Code) + "\x00" + i.Message
		if g := index[key]; g != nil && i.Level == g.level && i.Column == g.col && i.Line >= g.last && i.Line <= g.last+1 {
			g.count++
			if i.Line > g.last {
				g.last = i.Line
			}
			if i.Line < g.line {
				g.line = i.Line
			}
			continue
		}
		g := &group{file: i.File, line: i.Line, last: i.Line, col: i.Column, level: i.Level, code: i.Code, msg: i.Message, count: 1}
		index[key] = g
		order = append(order, g)
	}

	// Errors and warnings first, then style/info, so the serious ones read at
	// the top. Stable within each level by first appearance.
	rank := func(level string) int {
		switch level {
		case "error":
			return 0
		case "warning":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(order, func(a, b int) bool { return rank(order[a].level) < rank(order[b].level) })

	var b strings.Builder
	fmt.Fprintf(&b, "shellcheck: %d issue(s)\n", len(issues))
	for _, g := range order {
		var loc string
		switch {
		case g.count == 1:
			loc = fmt.Sprintf("%s:%d:%d", g.file, g.line, g.col)
		case g.line != g.last:
			loc = fmt.Sprintf("%s:%d-%d", g.file, g.line, g.last)
		default:
			loc = fmt.Sprintf("%s:%d", g.file, g.line)
		}
		fmt.Fprintf(&b, "  %s: %s  SC%d  %s", loc, g.level, g.code, g.msg)
		if g.count > 1 {
			fmt.Fprintf(&b, "  (×%d) [col %d]", g.count, g.col)
		}
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	var all strings.Builder
	fmt.Fprintf(&all, "shellcheck: %d issue(s)\n", len(issues))
	for _, i := range issues {
		fmt.Fprintf(&all, "  %s:%d:%d: %s  SC%d  %s\n", i.File, i.Line, i.Column, i.Level, i.Code, i.Message)
	}
	return Result{Text: text, Cut: len(issues) > 1, Complete: strings.TrimRight(all.String(), "\n")}
}
