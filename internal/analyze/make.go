package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planMake recognizes make and parses the compiler diagnostics its recipes
// emit. No flag is injected: make already prints every diagnostic in the
// compiler's own text, which stays the recall source. The shipped make filter
// keeps only the last 50 lines, so a build with many failures loses the earlier
// ones; this analyzer keeps every diagnostic and folds repeats.
func planMake(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "make" && baseName(argv[0]) != "gmake" {
		return Plan{}, false
	}
	return Plan{Name: "make", Argv: argv, Reduce: reduceMake}, true
}

// makeRecipeEcho matches make echoing the command it runs, "gcc -c src/f00.c
// -o f00.o". It names the command, not a result; the diagnostics below it carry
// the outcome, so it is dropped as noise.
var makeRecipeEcho = lazyre.New(`^\s*(g?cc|g\+\+|clang|clang\+\+|c\+\+)\s.*(-c|-o)\s`)

// makeEnterLeave matches the "make[1]: Entering/Leaving directory" noise the
// shipped filter also strips.
var makeEnterLeave = lazyre.New(`^make(\[\d+\])?: (Entering|Leaving) directory`)

// reduceMake parses make output. Every compiler diagnostic is kept and folded
// by message; every other non-blank line — a "make: *** [target] Error 1" line,
// a script's own output, a test summary — is kept verbatim, so the reason the
// build stopped is never lost.
func reduceMake(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !ccDiag.MatchString(text) && !strings.Contains(text, "make: ***") {
		return Result{}
	}
	return foldLines(raw, foldSpec{
		parse:   ccParse,
		excerpt: ccExcerpt,
		noise: func(line string) bool {
			return makeEnterLeave.MatchString(line) || makeRecipeEcho.MatchString(line)
		},
	})
}
