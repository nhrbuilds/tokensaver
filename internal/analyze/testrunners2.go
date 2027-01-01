package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planMocha recognizes mocha and parses its default (spec) reporter text. No
// flag is injected: the console output stays the recall source, so what is
// stored is exactly what the reader saw. The reduction drops only the passing
// and skipped test lines — which carry no diagnostic — and keeps every suite
// header, every failure and its whole stack, and the run summary.
func planMocha(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "mocha" {
		return Plan{}, false
	}
	// A user-chosen reporter changes the output shape; leave it to the
	// generic path.
	if hasFlag(argv, "-R", "--reporter") {
		return Plan{}, false
	}
	return Plan{Name: "mocha", Argv: argv, Reduce: reduceMocha}, true
}

// mochaPass matches a passing test line: "    ✔ case 0", with the check mark
// (U+2714) or the lighter check (U+2713). The multiline flag lets "^" match at
// the start of every line, not only the first.
var mochaPass = lazyre.New(`(?m)^[ \t]*[✔✓][ \t]`)

// reduceMocha parses mocha's spec reporter. The passing test lines and the
// blank runs around them are dropped; every suite header, every failure block
// (its title, message, diff and stack), every skip line and the summary are
// kept. The gate requires the summary line and at least one pass mark, so a
// foreign output makes the analyzer refuse and the generic path prints it.
func reduceMocha(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "passing") || !mochaPass.MatchString(text) {
		return Result{}
	}
	var out []string
	blank := false
	dropped := false
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if mochaPass.MatchString(line) {
			dropped = true
			continue
		}
		if strings.TrimSpace(line) == "" {
			if blank {
				continue
			}
			blank = true
			out = append(out, "")
			continue
		}
		blank = false
		out = append(out, strings.TrimRight(line, " \t"))
	}
	// Trim leading and trailing blanks left by the summary-only view.
	for len(out) > 0 && strings.TrimSpace(out[0]) == "" {
		out = out[1:]
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: dropped}
}
