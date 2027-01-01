package analyze

import "strings"

// planJest recognizes "jest" and "npx jest" and asks for the JSON report on
// stdout. The report is structured, so failures are exact.
func planJest(argv []string) (Plan, bool) {
	i := jsRunnerIndex(argv)
	if i < 0 || baseName(argv[i]) != "jest" {
		return Plan{}, false
	}
	// A user who asked for the JSON report gets the JSON report back.
	if hasFlag(argv, "--json") {
		return Plan{}, false
	}
	// --json prints the report to stdout; the human summary still goes to
	// stderr and is merged into the capture, which is what recall stores.
	out := insertArg(argv, i+1, "--json")
	return Plan{Name: "jest", Argv: out, Reduce: reduceJestJSON}, true
}

// planVitest recognizes "vitest run" (and "npx vitest run") and asks for its
// JSON report in a temporary file. A report on stdout does not work: vitest
// prints "JSON report written to …" to the same stream and the two writes
// interleave, truncating the JSON. The default reporter stays on, so the
// console still shows the human summary.
func planVitest(argv []string) (Plan, bool) {
	i := jsRunnerIndex(argv)
	if i < 0 || baseName(argv[i]) != "vitest" {
		return Plan{}, false
	}
	// Only "vitest run" is non-interactive; a bare "vitest" watches and must
	// never be rewritten.
	if !hasSub(argv, i+1, "run") {
		return Plan{}, false
	}
	// A user who chose a reporter gets exactly that reporter's output back.
	if hasFlag(argv, "--reporter") {
		return Plan{}, false
	}
	out := insertArg(argv, i+1, "--reporter=default")
	out = insertArg(out, i+2, "--reporter=json")
	out = insertArg(out, i+3, "--outputFile="+ReportArg)
	return Plan{Name: "vitest", Argv: out, ReportFile: true, Reduce: reduceJestJSON}, true
}

// jsRunnerIndex finds the runner word after an optional npx/pnpm/yarn prefix.
func jsRunnerIndex(argv []string) int {
	switch baseName(argv[0]) {
	case "npx", "pnpm", "yarn", "bunx":
		if len(argv) > 1 {
			return 1
		}
	}
	return 0
}

// hasSub reports whether the word at or after start matches sub.
func hasSub(argv []string, start int, sub string) bool {
	for _, a := range argv[start:] {
		if a == sub {
			return true
		}
		if !strings.HasPrefix(a, "-") {
			return false // the first bare word is the subcommand
		}
	}
	return false
}

// insertArg returns argv with v inserted at index i.
func insertArg(argv []string, i int, v string) []string {
	out := make([]string, 0, len(argv)+1)
	out = append(out, argv[:i]...)
	out = append(out, v)
	out = append(out, argv[i:]...)
	return out
}
