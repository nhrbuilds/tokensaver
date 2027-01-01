package analyze

import (
	"fmt"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planTsc recognizes the TypeScript compiler and parses its diagnostics. No
// flag is injected: tsc has no machine-readable stdout, and the text already
// carries every diagnostic, so the console output stays the recall source.
// The shipped tsc filter caps at 60 lines and would drop most of a large run;
// this analyzer keeps all of them.
func planTsc(argv []string) (Plan, bool) {
	if tsRunnerIndex(argv) < 0 {
		return Plan{}, false
	}
	// --showConfig prints JSON configuration, not diagnostics.
	if hasFlag(argv, "--showConfig") {
		return Plan{}, false
	}
	// --watch and --build loop or orchestrate builds; leave them alone.
	if hasFlag(argv, "--watch", "-w", "--build", "-b") {
		return Plan{}, false
	}
	return Plan{Name: "tsc", Argv: argv, Reduce: reduceTsc}, true
}

// tsRunnerIndex finds a tsc command word, directly or after npx/yarn/pnpm.
func tsRunnerIndex(argv []string) int {
	base := baseName(argv[0])
	if base == "tsc" {
		return 0
	}
	switch base {
	case "npx", "pnpm", "yarn", "bunx":
		if len(argv) > 1 && baseName(argv[1]) == "tsc" {
			return 1
		}
	}
	return -1
}

// tscPlain matches the non-TTY line: "src/app.ts(12,7): error TS2322: message".
// The (?m) flag is only needed for the whole-text gate; the per-line loop
// matches single lines, where ^ and $ already bind the ends.
var tscPlain = lazyre.New(`(?m)^(.+?)\((\d+),(\d+)\): (error|warning|message) (TS\d+): (.*)$`)

// tscPretty matches the TTY line with ANSI already stripped:
// "src/app.ts:12:7 - error TS2322: message".
var tscPretty = lazyre.New(`(?m)^(.+?):(\d+):(\d+) - (error|warning|message) (TS\d+): (.*)$`)

// tscSource matches the echoed source line of a pretty-mode code frame
// ("12 const bad = s;"), and tscCaret the art under it.
var (
	tscSource = lazyre.New(`^\s*(\d+) (.*)$`)
	tscCaret  = lazyre.New(`^\s*[~^]+\s*$`)
)

// ansiEscape strips terminal colour, which pretty mode adds around file names
// and line numbers before the diagnostic regex can read them.
var ansiEscape = lazyre.New("\x1b\\[[0-9;]*m")

// tscDiag accumulates one distinct diagnostic as its repeats are folded in.
type tscDiag struct {
	file  string
	first int
	last  int
	col   int
	sev   string
	code  string
	msg   string
	count int
	src   excerpts
}

// render formats the diagnostic from its current line span.
func (d *tscDiag) render() string {
	loc := fmt.Sprintf("%s(%d,%d)", d.file, d.first, d.col)
	if d.count > 1 {
		if d.first != d.last {
			loc = fmt.Sprintf("%s(%d-%d)", d.file, d.first, d.last)
		} else {
			loc = fmt.Sprintf("%s(%d)", d.file, d.first)
		}
	}
	line := fmt.Sprintf("  %s: %s %s: %s", loc, d.sev, d.code, d.msg)
	if d.count > 1 {
		line += fmt.Sprintf("  (×%d) [col %d]", d.count, d.col)
	}
	return line + d.src.under(d.count, d.sev)
}

// reduceTsc parses tsc diagnostics in either output form. Identical
// diagnostics that repeat collapse to one line naming the line range and the
// count; source echoes stay under their diagnostic and caret art is dropped.
// The "Found N errors" summary is kept, as is any other line (a project-level error, for example).
func reduceTsc(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	if !tscPlain.MatchString(text) && !tscPretty.MatchString(text) {
		return Result{}
	}

	var out []string
	index := map[string]*tscDiag{}
	spans := map[int]*tscDiag{} // by position in out, rendered at the end
	// owner and block collect the lines under the current diagnostic.
	var owner *tscDiag
	var block []excerptLine
	at := 0
	closeBlock := func() {
		if owner != nil {
			owner.src.add(at, block)
		}
		owner, block = nil, nil
	}
	lines := strings.Split(text, "\n")
	isDiag := func(line string) bool { return tscPlain.MatchString(line) || tscPretty.MatchString(line) }
	framed := func(line string) bool { return tscSource.MatchString(line) || tscCaret.MatchString(line) }
	for i, line := range lines {
		m := tscPlain.FindStringSubmatch(line)
		if m == nil {
			m = tscPretty.FindStringSubmatch(line)
		}
		if m == nil {
			t := strings.TrimSpace(line)
			if t == "" || tscCaret.MatchString(line) {
				continue
			}
			if f := tscSource.FindStringSubmatch(line); f != nil && owner != nil {
				n, _ := strconv.Atoi(f[1])
				block = append(block, excerptLine{n, " " + strings.TrimRight(f[2], " \t")})
				continue
			}
			// The closing summary, and the file table after it, belong to no
			// diagnostic.
			if strings.HasPrefix(t, "Found ") {
				closeBlock()
			}
			// The summary and any other non-diagnostic line are kept verbatim.
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		lineNo, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		closeBlock()
		at = lineNo
		key := m[1] + "\x00" + m[4] + "\x00" + m[5] + "\x00" + m[6]
		alone := continued(lines[i+1:], isDiag, framed)
		if d := index[key]; !alone && d != nil && col == d.col && lineNo == d.last+1 && d.last-d.first+1 == d.count {
			d.count++
			if lineNo > d.last {
				d.last = lineNo
			}
			if lineNo < d.first {
				d.first = lineNo
			}
			owner = d
			continue
		}
		d := &tscDiag{file: m[1], first: lineNo, last: lineNo, col: col, sev: m[4], code: m[5], msg: m[6], count: 1}
		if !alone {
			index[key] = d
		}
		spans[len(out)] = d
		owner = d
		out = append(out, "")
	}
	closeBlock()
	for i, d := range spans {
		out[i] = d.render()
	}
	if len(out) == 0 {
		return Result{}
	}
	body := strings.TrimRight(strings.Join(out, "\n"), "\n")
	return Result{Text: body, Cut: true}
}
