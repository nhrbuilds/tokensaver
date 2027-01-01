package analyze

import (
	"strconv"
	"strings"
	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planCC recognizes the C/C++ compilers. Unlike the test runners, no flag is
// injected: the compiler's own text already carries every diagnostic, and a
// SARIF form would replace the readable output that recall stores with JSON and
// would drop linker errors entirely. A text parse keeps the command exactly as
// written and the console output as the recall source.
func planCC(argv []string) (Plan, bool) {
	if !isCCompiler(argv[0]) {
		return Plan{}, false
	}
	return Plan{Name: "cc", Argv: argv, Reduce: reduceCC}, true
}

// isCCompiler reports whether the command word is a C/C++ compiler whose text
// diagnostics follow the "file:line:col: severity: message" shape.
func isCCompiler(arg string) bool {
	switch baseName(arg) {
	case "gcc", "g++", "cc", "c++", "clang", "clang++":
		return true
	}
	return false
}

// ccDiag is the header of a compiler diagnostic:
// "file.c:12:5: error: message [-Wflag]".
var ccDiag = lazyre.New(`(?m)^(.+?):(\d+):(\d+): (fatal error|error|warning|note|remark|pedwarn): (.*)$`)

// ccGutter splits a gutter line into its line number, if any, and the rest.
var ccGutter = lazyre.New(`^\s*(\d*)\s*\|(.*)$`)

// ccExcerpt reads a source echo, or a label or fix-it under it. Underlines
// alone are dropped: the header already gives the column.
func ccExcerpt(line string) (excerptLine, bool) {
	m := ccGutter.FindStringSubmatch(line)
	if m == nil {
		return excerptLine{}, false
	}
	if n, err := strconv.Atoi(m[1]); err == nil {
		if strings.TrimSpace(m[2]) == "" {
			return excerptLine{}, true
		}
		return excerptLine{n, strings.TrimRight(m[2], " \t")}, true
	}
	if strings.Trim(m[2], " \t^~|-+_") == "" {
		return excerptLine{}, true
	}
	return excerptLine{0, "|" + strings.TrimRight(m[2], " \t")}, true
}

// ccDiagLine is the shared diagnostic shape, parsed from a compiler line.
func ccParse(line string) (diag, bool) {
	m := ccDiag.FindStringSubmatch(line)
	if m == nil {
		return diag{}, false
	}
	lineNo, _ := strconv.Atoi(m[2])
	col, _ := strconv.Atoi(m[3])
	return diag{file: m[1], line: lineNo, col: col, sev: m[4], msg: m[5]}, true
}

// reduceCC parses compiler text into every distinct diagnostic plus a count.
// A diagnostic that repeats with an identical message collapses to one line
// whose location spans every repetition, so a flood of one repeated error
// becomes a single line without losing a location. Source echoes stay under
// their diagnostic and underline art is dropped; every other line (a context line, a note continuation, a linker
// error) is kept, because it may be the reason the build failed.
func reduceCC(raw []byte) Result {
	text := string(raw)
	if !ccDiag.MatchString(text) && !strings.Contains(text, "ld:") && !strings.Contains(text, "error:") {
		return Result{}
	}
	folded := foldLines(raw, foldSpec{
		parse:   ccParse,
		excerpt: ccExcerpt,
	})
	// A diagnostic in the echoed source (e.g. #error) must survive too.
	// Compress the entire record, including the echo and caret, in that case.
	if len(raw) >= 512 && guard.Hides(raw, []byte(folded.Text)) {
		lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		if view, ok := compactSeries(lines, 6); ok {
			return Result{Text: strings.Join(view, "\n"), Cut: true}
		}
	}
	return preferSeries(raw, folded)
}
