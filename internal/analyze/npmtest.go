package analyze

import (
	"strings"

	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planNpmTest recognizes "npm test", "yarn test" and "pnpm test" and parses
// the test runner's own text output.
//
// No flag is injected, and that is a deliberate decision rather than a
// limitation. "npm test" runs whatever the package's "test" script says, which
// may be jest, vitest, mocha, a shell command, or nothing at all. Injecting
// "--json" into a script that is not jest changes what the script does: a
// "test" script of "echo hello" would fail with "exit: too many arguments"
// where it had succeeded. So the wrapper is recognized, but its script is run
// exactly as written and its output is parsed as text.
//
// The same applies to "yarn test" and "pnpm test".
func planNpmTest(argv []string) (Plan, bool) {
	i := packageManagerIndex(argv)
	if i < 0 || !isPackageManager(argv[i]) {
		return Plan{}, false
	}
	// The test script must be the command's own subcommand: "npm test",
	// "npm run test", "yarn test", "pnpm test".
	if !hasSub(argv, i+1, "test") && !hasNpmRunTest(argv, i+1) {
		return Plan{}, false
	}
	return Plan{Name: "npm-test", Argv: argv, Reduce: reduceNpmTest}, true
}

// isPackageManager reports whether the word is a JavaScript package manager
// whose "test" script runs a test runner.
func isPackageManager(arg string) bool {
	switch baseName(arg) {
	case "npm", "yarn", "pnpm":
		return true
	}
	return false
}

// packageManagerIndex finds the package manager word, which is the first word
// unless a wrapper such as npx comes first. Unlike jsRunnerIndex, it does not
// step over the manager to the tool it runs: for "yarn test" the manager is
// "yarn" and the script is "test".
func packageManagerIndex(argv []string) int {
	if len(argv) == 0 {
		return -1
	}
	if baseName(argv[0]) == "npx" && len(argv) > 1 {
		return 1
	}
	return 0
}

// hasNpmRunTest reports whether the words after the runner are "run test".
func hasNpmRunTest(argv []string, start int) bool {
	seen := false
	for _, a := range argv[start:] {
		if a == "run" {
			seen = true
			continue
		}
		if a == "test" {
			return seen
		}
		if !strings.HasPrefix(a, "-") {
			return false
		}
	}
	return false
}

// jestSummary matches jest's run summary: "Test Suites: 1 failed, 2 passed".
var jestSummary = lazyre.New(`(?m)^Test Suites: .*$`)

// jestSummaryLine recognizes the lines that make up jest's closing run
// summary. Once one appears the runner has left the per-suite blocks, so the
// remaining lines are kept as written.
var jestSummaryLine = lazyre.New(`^(Test Suites:|Tests:|Snapshots:|Time:|Ran all test suites)`)

// jestStackLine matches a stack frame: "      at fn (file:line:col)".
var jestStackLine = lazyre.New(`^\s+at\s+(.+)$`)

// jestEmptyCodeLine matches a source-context line with no source on it, such
// as the "4 |" jest prints for the last line of a file.
var jestEmptyCodeLine = lazyre.New(`^\s*>?\s*\d+ \|\s*$`)

// jestCaretLine matches the caret line under a source-context line:
// "        |             ^".
var jestCaretLine = lazyre.New(`^\s*\|(\s*\^)+\s*$`)

// npmNotice matches npm's own progress lines: "npm notice run jest". Error
// lines are excluded on purpose: "npm error code ELIFECYCLE" is the only
// status line of a failed run and is kept.
var npmNotice = lazyre.New(`^npm (notice|warn) `)

// jestPassLine matches one passing test in jest's verbose list, which always
// ends with its duration.
var jestPassLine = lazyre.New(`^\s+✓ .+ \(\d+ m?s\)$`)

// jestSuiteLine matches the start of jest's suite header. It is anchored at
// column zero on purpose: indented text is console or assertion content, not
// a suite boundary. The captured path is validated by looksLikeTestPath.
var jestSuiteLine = lazyre.New(`^(PASS|FAIL)\s+(\S+)`)

// jestFailureLine matches the "●" title of one failure block (or "● Console").
// Failure titles sit at the reporter's small indent; deeper text is message
// content and must not reset the state.
var jestFailureLine = lazyre.New(`^ {0,2}●(\s|$)`)

// jestConsoleLine matches jest's console section header ("  console.log",
// and older forms such as "  console.log src/a.test.js:5").
var jestConsoleLine = lazyre.New(`^ {0,2}console\.[A-Za-z]+(\s.*)?$`)

// jestSnapshotLine introduces a snapshot or diff block.
var jestSnapshotLine = lazyre.New(`^\s*[-+]\s*(Snapshot|Received|Expected)\b`)

// jestAssertionValueLine introduces the multiline expected or received value
// of an equality assertion.
var jestAssertionValueLine = lazyre.New(`^\s*(Expected|Received):`)

// jestState is the parser's view of where the current line sits in jest's
// output. It starts conservative: nothing is dropped until its shape places
// the line in a recognised, removable section.
type jestState int

const (
	stateOutside     jestState = iota // before or between recognised suites
	stateSuiteHeader                  // suite header seen, listing may follow
	statePassList                     // verbose passing-test listing
	stateConsole                      // console.* section
	stateFailure                      // failure details after "●"
	stateAssertion                    // expected/received assertion values
	stateSnapshot                     // snapshot or object diff
	stateStack                        // stack frames under a failure
	stateSummary                      // closing run summary
	stateUnknown                      // unrecognised or interleaved output
)

// looksLikeTestPath reports whether the token after PASS/FAIL names a file or
// path, so runner-like application text such as "PASS build complete" is not
// mistaken for a suite boundary.
func looksLikeTestPath(tok string) bool {
	if tok == "" {
		return false
	}
	if strings.ContainsAny(tok, `/\`) {
		for _, r := range tok {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				return true
			}
		}
		return false
	}
	dot := strings.LastIndexByte(tok, '.')
	if dot <= 0 || dot == len(tok)-1 {
		return false
	}
	for _, r := range tok[dot+1:] {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	return true
}

// isJestSuiteHeader reports whether the line is a jest suite boundary.
func isJestSuiteHeader(line string) bool {
	m := jestSuiteLine.FindStringSubmatch(line)
	return m != nil && looksLikeTestPath(m[2])
}

// hasIndent reports whether the line starts with horizontal whitespace.
func hasIndent(line string) bool {
	return len(line) > 0 && (line[0] == ' ' || line[0] == '	')
}

// reduceNpmTest parses the test output a package manager's test script
// produces.
//
// The reducer is a line-oriented state machine. A line is dropped only when
// its state makes it verified noise:
//
//   - package manager progress notices outside console or failure output;
//   - passing test entries in a verbose listing under a suite header, and
//     only when the guard agrees the name is not a diagnostic;
//   - empty source-context and caret lines in bare failure details;
//   - dependency stack frames, never project frames.
//
// Console sections, assertion values, snapshot blocks, summaries and
// unrecognised or interleaved text preserve every line, including lines that
// merely look like a suite header, a passing checkmark or a stack frame.
//
// The gate requires jest's own summary line, so output from a different
// runner is never claimed: the analyzer refuses and the generic path prints
// it unchanged.
func reduceNpmTest(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	// Normalise line endings so the line-shaped matches behave the same on
	// CRLF and LF input.
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "")
	if !jestSummary.MatchString(text) {
		return Result{}
	}
	var out []string
	dropped := false
	blank := false
	state := stateOutside
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		t := strings.TrimSpace(line)

		// Section markers are the only lines allowed to change state across
		// suite boundaries. They are always kept.
		switch {
		case isJestSuiteHeader(line):
			state = stateSuiteHeader
			out = append(out, strings.TrimRight(line, " \t"))
			blank = false
			continue
		case jestSummaryLine.MatchString(line):
			state = stateSummary
			out = append(out, strings.TrimRight(line, " \t"))
			blank = false
			continue
		case jestFailureLine.MatchString(line):
			state = stateFailure
			out = append(out, strings.TrimRight(line, " \t"))
			blank = false
			continue
		case jestConsoleLine.MatchString(line):
			state = stateConsole
			out = append(out, strings.TrimRight(line, " \t"))
			blank = false
			continue
		}

		// Inside a failure block, classify the start of protected
		// sub-blocks before deciding whether the line can be dropped.
		if state == stateFailure {
			switch {
			case jestSnapshotLine.MatchString(line):
				state = stateSnapshot
			case jestAssertionValueLine.MatchString(line):
				state = stateAssertion
			case jestStackLine.MatchString(line):
				state = stateStack
			}
		}

		drop := false
		switch state {
		case stateOutside:
			if npmNotice.MatchString(line) {
				drop = true
			}
		case stateSuiteHeader, statePassList:
			switch {
			case jestPassLine.MatchString(line):
				if !guard.HasDiagnostic([]byte(line)) {
					drop = true
				}
				state = statePassList
			case t == "":
				state = stateOutside
			case !hasIndent(line):
				// Column-zero text cannot be part of a test listing.
				state = stateUnknown
			default:
				state = statePassList
			}
		case stateFailure:
			if jestEmptyCodeLine.MatchString(line) || jestCaretLine.MatchString(line) {
				drop = true
			} else if m := jestStackLine.FindStringSubmatch(line); m != nil && isDependencyFrame(m[1]) {
				drop = true
			}
		case stateStack:
			if m := jestStackLine.FindStringSubmatch(line); m != nil && isDependencyFrame(m[1]) {
				drop = true
			}
		case stateSummary:
			if npmNotice.MatchString(line) {
				drop = true
			}
		}
		if drop {
			dropped = true
			continue
		}
		if t == "" {
			// Collapse runs of blank lines left by dropped noise, but keep
			// blank lines inside protected output.
			protected := state == stateConsole || state == stateSnapshot ||
				state == stateAssertion || state == stateUnknown
			if !protected && blank {
				dropped = true
				continue
			}
			blank = true
			out = append(out, "")
			continue
		}
		blank = false
		out = append(out, strings.TrimRight(line, " \t"))
	}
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
