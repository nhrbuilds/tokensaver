package analyze

import (
	"bytes"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// eslint and mypy run exactly as written: their JSON forms are larger than
// their text on a small run. The reducers below read the default text, fold
// repeated findings while listing every position, and give up on any shape
// they do not know.

// planEslint recognizes eslint (and npx eslint).
func planEslint(argv []string) (Plan, bool) {
	i := jsRunnerIndex(argv)
	if i < 0 || baseName(argv[i]) != "eslint" {
		return Plan{}, false
	}
	// A user who chose a format gets exactly that format back.
	if hasFlag(argv, "--format", "-f", "--init", "--version", "--help", "--print-config", "--debug", "--env-info") {
		return Plan{}, false
	}
	return Plan{Name: "eslint", Argv: argv, Reduce: reduceEslint}, true
}

// planMypy recognizes mypy.
func planMypy(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "mypy" || hasFlag(argv, "--output", "-O") {
		return Plan{}, false
	}
	return Plan{Name: "mypy", Argv: argv, Reduce: reduceMypy}, true
}

// lintFinding is one finding, or one group of identical findings.
type lintFinding struct {
	head string   // "file:" for mypy, the indent for eslint
	pos  []string // every "line:column" of the group
	tail string   // severity, message and rule
	sev  string
	src  excerpts
}

// lintView collects output lines and folds findings that share head and tail.
type lintView struct {
	lines []*lintFinding // a verbatim line has no positions
	index map[string]*lintFinding
}

// keep adds a line as it is and ends the current folding block.
func (v *lintView) keep(line string) {
	v.lines = append(v.lines, &lintFinding{head: line})
	v.index = nil
}

func (v *lintView) add(head, pos, tail string, fold bool) *lintFinding {
	key := head + "\x00" + tail
	if f := v.index[key]; fold && f != nil {
		f.pos = append(f.pos, pos)
		return f
	}
	f := &lintFinding{head: head, pos: []string{pos}, tail: tail}
	v.lines = append(v.lines, f)
	if !fold {
		return f
	}
	if v.index == nil {
		v.index = map[string]*lintFinding{}
	}
	v.index[key] = f
	return f
}

func (v *lintView) result(raw string) Result {
	var b strings.Builder
	for _, f := range v.lines {
		b.WriteString(f.head)
		if len(f.pos) > 0 {
			b.WriteString(strings.Join(f.pos, ",") + f.tail)
			b.WriteString(f.src.under(len(f.pos), f.sev))
		}
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	return Result{Text: text, Cut: text != strings.TrimRight(raw, "\n")}
}

func textLines(raw []byte) []string {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	return lines
}

var (
	// "  12:5   error  message   rule-id" of the stylish formatter.
	eslintFinding = lazyre.New(`^\s+(\d+:\d+)\s+(error|warning)\s+(.*\S)\s*$`)
	eslintSummary = lazyre.New(`^✖ (\d+) problems? \(`)
	// The table padding between the message and the rule.
	eslintPadding = lazyre.New(`^(.*?\S)\s{2,}(\S+)$`)
)

// reduceEslint reads eslint's default "stylish" report. The number of findings
// read must equal the number the summary states; a multi-line message, a crash
// or another formatter therefore leaves the output unclaimed.
func reduceEslint(raw []byte) Result {
	// Stylish reports require a summary. Reject unrelated logs before
	// splitting every line or attempting the per-finding expressions.
	if !bytes.Contains(raw, []byte("✖")) {
		return Result{}
	}
	lines := textLines(raw)
	v := &lintView{}
	inFile, seenFile, summarized := false, false, false
	count, stated := 0, -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			inFile = false
			continue
		}
		if m := eslintFinding.FindStringSubmatch(line); m != nil && inFile {
			count++
			rest := eslintPadding.ReplaceAllString(m[3], "$1  $2")
			v.add("  ", m[1], "  "+m[2]+"  "+rest, true)
			continue
		}
		if m := eslintSummary.FindStringSubmatch(line); m != nil && !inFile {
			stated, _ = strconv.Atoi(m[1])
			summarized = true
			v.keep(line)
			continue
		}
		switch {
		case !inFile && !summarized && line[0] != ' ' && i+1 < len(lines) && eslintFinding.MatchString(lines[i+1]):
			inFile, seenFile = true, true
		case inFile || (seenFile && !summarized):
			return Result{}
		}
		v.keep(line)
	}
	if count == 0 || count != stated {
		return Result{}
	}
	return preferSeries(raw, v.result(string(raw)))
}

var (
	// "a.py:3: error: msg", with any of the column and end position forms.
	mypyFinding = lazyre.New(`^(.+?:)(\d+(?::\d+)*): (error|note|warning): (.*)$`)
	mypySummary = lazyre.New(`^(Found \d+ errors? in |Success: )`)
	mypyCode    = lazyre.New(`^(.*\S)\s+(\[[a-z0-9-]+\])$`)
	mypyCaret   = lazyre.New(`^\s+\^[~^]*\s*$`)
)

// prettyBlock reads the --pretty form of one finding starting after its first
// line: wrapped message lines, the source line and the caret line. It returns
// the message parts and the number of lines used, or zero when the lines do
// not have that shape.
func prettyBlock(lines []string) (wrapped []string, used int) {
	for i, line := range lines {
		if strings.HasPrefix(line, "    ") {
			if i+1 < len(lines) && mypyCaret.MatchString(lines[i+1]) {
				return wrapped, i + 2
			}
			break
		}
		if line == "" || line[0] == ' ' || mypyFinding.MatchString(line) || mypySummary.MatchString(line) {
			break
		}
		wrapped = append(wrapped, strings.TrimSpace(line))
	}
	return nil, 0
}

// reduceMypy reads mypy's default text, with or without columns and --pretty.
// Source echoes stay under their finding, caret art is dropped and wrapped
// messages are joined.
// Every other line is kept. A finding folds only when nothing is attached to
// it, so notes stay under their error.
func reduceMypy(raw []byte) Result {
	lines := textLines(raw)
	type entry struct {
		m      []string // nil for a verbatim line
		line   string
		source string // the --pretty source echo
	}
	var entries []entry
	found := false
	for i := 0; i < len(lines); i++ {
		m := mypyFinding.FindStringSubmatch(lines[i])
		if m == nil {
			entries = append(entries, entry{line: lines[i]})
			continue
		}
		found = true
		source := ""
		if wrapped, used := prettyBlock(lines[i+1:]); used > 0 {
			source = strings.TrimPrefix(lines[i+used-1], "    ")
			msg := strings.Join(append([]string{strings.TrimRight(m[4], " ")}, wrapped...), " ")
			m[4] = mypyCode.ReplaceAllString(msg, "$1  $2")
			i += used
		}
		entries = append(entries, entry{m: m, source: source})
	}
	if !found {
		return Result{}
	}
	v := &lintView{}
	for i, e := range entries {
		if e.m == nil {
			v.keep(e.line)
			continue
		}
		alone := e.m[3] != "note"
		if alone && i+1 < len(entries) {
			next := entries[i+1]
			if next.m != nil {
				alone = next.m[3] != "note"
			} else {
				alone = mypySummary.MatchString(next.line)
			}
		}
		f := v.add(e.m[1], e.m[2], ": "+e.m[3]+": "+e.m[4], alone)
		if e.source != "" {
			number, _, _ := strings.Cut(e.m[2], ":")
			at, _ := strconv.Atoi(number)
			f.sev = e.m[3]
			f.src.add(at, []excerptLine{{at, " " + e.source}})
		}
	}
	return preferSeries(raw, v.result(string(raw)))
}
