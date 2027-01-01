package analyze

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"tokensaver/internal/lazyre"
)

// planGoTest recognizes "go test -v" and adds -json so the result parses as
// an event stream.
//
// Without -v the command is left alone: the event stream carries passing
// tests' output that the plain command never prints, so any rewrite can print
// more than the command would have. -list and -bench are left alone too: their
// names and timings are the result, and the summary has no place for them.
// -fuzz is left alone because the fuzzing progress is the result.
//
// The user who passed -json themselves is left alone: they asked for machine
// output and the machine output is what they get.
//
// The event stream of a verbose run reconstructs the command's own text byte
// for byte, including writes to stderr, so the recall entry is exactly what
// the reader would have seen.
func planGoTest(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "go" || len(argv) < 2 || argv[1] != "test" {
		return Plan{}, false
	}
	if !slices.ContainsFunc(argv, isGoVerboseFlag) {
		return Plan{}, false
	}
	// "go test -c" only compiles the test binary; under -json it prints no
	// events, so the analyzer would summarize nothing.
	if hasFlag(argv, "-json", "--json", "-c",
		"-list", "--list", "-test.list",
		"-bench", "--bench", "-test.bench",
		"-fuzz", "--fuzz", "-test.fuzz", "--test.fuzz") {
		return Plan{}, false
	}
	// -C must stay the first flag after "test".
	at := 2
	if len(argv) > 2 {
		switch flag, _, joined := strings.Cut(argv[2], "="); {
		case flag != "-C" && flag != "--C":
		case joined:
			at = 3
		case len(argv) > 3:
			at = 4
		}
	}
	out := slices.Insert(slices.Clone(argv), at, "-json")
	return Plan{Name: "go-test", Argv: out, Reduce: reduceGoTestJSON}, true
}

// isGoVerboseFlag reports whether arg turns verbose output on.
func isGoVerboseFlag(arg string) bool {
	switch arg {
	case "-v", "--v", "-v=true", "-test.v", "-test.v=true":
		return true
	}
	return false
}

// event is the subset of `go test -json` output this analyzer reads. cmd/go
// defines the shape; the fields used here are stable for versions that support
// -json.
type event struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	Test       string  `json:"Test"`
	Output     string  `json:"Output"`
	ImportPath string  `json:"ImportPath"`
	Elapsed    float64 `json:"Elapsed"`
}

// strayDiag matches compiler diagnostics that arrive outside the event
// stream. Before Go 1.24 a build error is printed as plain lines, not as
// build-output events: "# pkg" and "./x_test.go:5:2: undefined: foo".
var strayDiag = lazyre.New(`^(# \S|\S+\.go:\d+:\d+: )`)

// reduceGoTestJSON parses the event stream into a failure-focused summary and
// reconstructs the command's literal output for the fallback path.
func reduceGoTestJSON(raw []byte) Result {
	var (
		original strings.Builder
		events   []event
		stray    []string
		unparsed []string
		failed   bool
		sawEvent bool
	)
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		line := bytes.TrimRight(sc.Bytes(), "\r\n")
		if len(line) == 0 {
			continue
		}
		var e event
		if json.Unmarshal(line, &e) != nil || e.Action == "" {
			// A line the toolchain did not wrap as an event (a raw write that
			// bypassed it) still belongs to the reconstruction, and a
			// compiler diagnostic outside the stream belongs to the summary
			// too: on toolchains without build-output events it is the only
			// form a build error takes.
			s := string(line)
			original.WriteString(s)
			original.WriteByte('\n')
			unparsed = append(unparsed, s)
			failed = failed || strings.HasPrefix(s, "FAIL")
			if strayDiag.MatchString(s) && !strings.HasPrefix(s, "FAIL") && !strings.HasPrefix(s, "ok ") {
				stray = append(stray, s)
			}
			continue
		}
		sawEvent = true
		failed = failed || e.Action == "fail" || e.Action == "build-fail"
		events = append(events, e)
		if e.Output != "" {
			original.WriteString(e.Output)
		}
	}
	if !sawEvent {
		return Result{}
	}
	full := original.String()

	text := goTestSummary(events)
	// A failed run keeps every line outside the event stream: nothing says
	// which of them explains the failure.
	if failed {
		stray = unparsed
	}
	if len(stray) > 0 {
		text += "\n\n" + strings.Join(stray, "\n")
	}
	// An empty or identical summary is not a reduction. Reporting the full
	// text as both the view and the reconstruction lets the caller fall
	// through to its own path when they match.
	if strings.TrimSpace(text) == "" || text == full {
		return Result{Text: full, Full: full}
	}
	// Any difference between the summary and the command's own text is a cut
	// that must be disclosed, whether the run passed or failed: a passing run
	// still drops every "--- PASS" body.
	// "[?]" marks a test that never reported a result.
	clean := len(stray) == 0 && !strings.Contains(text, "[FAIL]") &&
		!strings.Contains(text, "[build failed]") && !strings.Contains(text, "[?]")
	return Result{Text: text, Full: full, Cut: true, Clean: clean}
}

// pkgResult accumulates one package's outcome.
type pkgResult struct {
	name              string
	pass, fail, skip  int
	buildFailed       bool
	buildErrors       []string
	packageFailOutput []string
	coverage          []string
	failedTests       map[string][]string
	skipped           map[string]bool
	// started and finished track tests by their run and terminal events, so
	// a run that was killed mid-test still reports the test that never
	// answered instead of reading as a pass.
	started  map[string]bool
	finished map[string]bool
	// failOrder records each failing test once, in first-seen order. It is
	// separate from failedTests because a test's output events arrive before
	// its fail event, so membership in failedTests cannot indicate that the
	// test has already been ordered.
	failOrder []string
	seenFail  map[string]bool
	order     []string // tests in the order they first printed
}

// goCrash matches the first line of a report the runtime or the race detector
// prints. test2json may attribute it to a test that had already passed.
var goCrash = lazyre.New(`^(panic: |fatal error: |unexpected fault address|SIGQUIT: |SIGSEGV: |WARNING: DATA RACE)`)

// errorLog matches a log line that reports a problem, wherever it was printed.
var errorLog = lazyre.New(`\b(ERROR|FATAL|PANIC)\b|(?i:\b(error|fatal|panic):|level=(error|fatal)\b|\[(error|fatal)\])`)

// maxErrorLogs bounds the error lines listed from tests that passed.
const maxErrorLogs = 20

// goTestSummary builds the reduced view. It keeps, whole: every build error,
// every package-level failure, every failed test's complete output block, and
// the output of every test that was skipped or never reported a result. Passing
// tests' bodies are dropped and counted, except error log lines and, in a crashed package, whatever may
// explain the crash.
func goTestSummary(events []event) string {
	pkgs := map[string]*pkgResult{}
	var order []string
	get := func(name string) *pkgResult {
		if p, ok := pkgs[name]; ok {
			return p
		}
		p := &pkgResult{name: name, failedTests: map[string][]string{}, seenFail: map[string]bool{}, skipped: map[string]bool{}, started: map[string]bool{}, finished: map[string]bool{}}
		pkgs[name] = p
		order = append(order, name)
		return p
	}

	for _, e := range events {
		switch e.Action {
		case "build-output":
			p := get(e.ImportPath)
			for _, l := range strings.Split(e.Output, "\n") {
				if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
					p.buildErrors = append(p.buildErrors, t)
				}
			}
		case "build-fail":
			get(e.ImportPath).buildFailed = true
		case "run":
			if e.Test != "" {
				get(e.Package).started[e.Test] = true
			}
		case "pass":
			if e.Test != "" {
				p := get(e.Package)
				p.pass++
				p.finished[e.Test] = true
			} else {
				get(e.Package) // ensure the package exists
			}
		case "skip":
			if e.Test != "" {
				p := get(e.Package)
				p.skip++
				p.finished[e.Test] = true
				p.skipped[e.Test] = true
			}
		case "fail":
			p := get(e.Package)
			if e.Test != "" {
				p.fail++
				p.finished[e.Test] = true
				if !p.seenFail[e.Test] {
					p.seenFail[e.Test] = true
					p.failOrder = append(p.failOrder, e.Test)
				}
			}
		case "output":
			if e.Output == "" {
				continue
			}
			p := get(e.Package)
			if e.Test != "" {
				if _, seen := p.failedTests[e.Test]; !seen {
					p.order = append(p.order, e.Test)
				}
				p.failedTests[e.Test] = append(p.failedTests[e.Test], e.Output)
			} else {
				t := strings.TrimSpace(e.Output)
				// The "ok" line repeats the figure of the "coverage:" line.
				if strings.Contains(t, "coverage: ") && !strings.HasPrefix(t, "ok ") && !strings.HasPrefix(t, "ok\t") {
					p.coverage = append(p.coverage, t)
				}
				if t != "" && !strings.HasPrefix(t, "=== RUN") && !strings.HasPrefix(t, "--- PASS") {
					p.packageFailOutput = append(p.packageFailOutput, t)
				}
			}
		}
	}

	totalPass, totalFail, totalSkip := 0, 0, 0
	for _, p := range pkgs {
		totalPass += p.pass
		totalFail += p.fail
		totalSkip += p.skip
	}
	// Package-level fail events, computed once: rescanning the stream per
	// package is quadratic on a large run.
	failedPkgs := map[string]bool{}
	for _, e := range events {
		if e.Action == "fail" && e.Test == "" {
			failedPkgs[e.Package] = true
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Go test: %d passed, %d failed", totalPass, totalFail)
	if totalSkip > 0 {
		fmt.Fprintf(&b, ", %d skipped", totalSkip)
	}
	fmt.Fprintf(&b, " in %d packages\n", len(pkgs))

	// Build failures first: a package that did not compile has no test detail.
	for _, name := range order {
		p := pkgs[name]
		if !p.buildFailed || len(p.buildErrors) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s [build failed]\n", compactPkg(p.name))
		for _, l := range p.buildErrors {
			fmt.Fprintf(&b, "  %s\n", l)
		}
	}

	// Coverage is a result the user asked for, so it survives a passing run. A
	// failed package already carries it in its [FAIL] block.
	for _, name := range order {
		p := pkgs[name]
		if failedPkgs[p.name] {
			continue
		}
		for _, l := range p.coverage {
			fmt.Fprintf(&b, "\n%s %s", compactPkg(p.name), l)
		}
	}
	// One section per package, so its verdict lines follow its results.
	var logs []string
	seenLog := map[string]bool{}
	for _, name := range order {
		p := pkgs[name]
		var unreported, others []string
		for test := range p.started {
			if !p.finished[test] {
				unreported = append(unreported, test)
			}
		}
		for test := range p.finished {
			if !p.seenFail[test] && !p.skipped[test] {
				others = append(others, test)
			}
		}
		sort.Strings(unreported)
		sort.Strings(others)
		skipped := slices.Sorted(maps.Keys(p.skipped))
		// The package-level block: a panic or timeout with no owning test. A
		// package whose tests also failed can still end in one. When test
		// results follow, the verdict lines are written after them.
		var verdict []string
		if failedPkgs[p.name] && !p.buildFailed && len(p.packageFailOutput) > 0 {
			block := p.packageFailOutput
			if p.fail > 0 || len(skipped) > 0 || len(unreported) > 0 {
				block = nil
				for _, l := range p.packageFailOutput {
					if isPackageVerdict(l, p.name) {
						verdict = append(verdict, l)
					} else {
						block = append(block, l)
					}
				}
			}
			// Without a failed test this header is what marks the failure.
			if len(block) > 0 || p.fail == 0 {
				fmt.Fprintf(&b, "\n%s [FAIL]\n", compactPkg(p.name))
				for _, l := range block {
					fmt.Fprintf(&b, "  %s\n", l)
				}
			}
		}
		// Tests that started but never reported a result: the run was killed
		// before they finished, and a summary without them would read as a
		// pass.
		if len(unreported) > 0 {
			fmt.Fprintf(&b, "\n%s (%d tests did not report a result)\n", compactPkg(p.name), len(unreported))
			silent := 0
			for _, test := range unreported {
				// The names of silent tests are capped; output never is.
				if len(p.failedTests[test]) == 0 || !slices.ContainsFunc(testLines(p.failedTests[test]), isTestOutput) {
					if silent++; silent > 20 {
						continue
					}
				}
				fmt.Fprintf(&b, "  [?] %s\n", test)
				writeTestLines(&b, testLines(p.failedTests[test]))
			}
			if silent > 20 {
				fmt.Fprintf(&b, "  … and %d more\n", silent-20)
			}
		}
		// Failed tests, kept whole.
		if p.fail > 0 {
			fmt.Fprintf(&b, "\n%s (%d passed, %d failed)\n", compactPkg(p.name), p.pass, p.fail)
			sorted := append([]string(nil), p.failOrder...)
			sort.Strings(sorted)
			for _, test := range sorted {
				fmt.Fprintf(&b, "  [FAIL] %s\n", test)
				writeTestLines(&b, testLines(p.failedTests[test]))
			}
		} else if len(skipped) > 0 {
			fmt.Fprintf(&b, "\n%s (%d skipped)\n", compactPkg(p.name), len(skipped))
		}
		// Every skipped test with every line of its reason.
		for _, test := range skipped {
			lines := slices.DeleteFunc(testLines(p.failedTests[test]), func(l string) bool {
				return strings.HasPrefix(strings.TrimSpace(l), "=== NAME")
			})
			if !slices.ContainsFunc(lines, isSkipLine) {
				lines = append(lines, "--- SKIP: "+test)
			}
			writeTestLines(&b, lines)
		}
		// Output of tests that passed.
		var tails map[string]int
		if failedPkgs[name] && !p.buildFailed && p.diedWithoutTrace() {
			tails = p.tailStarts()
		}
		var omitted []string
		for _, test := range others {
			lines := testLines(p.failedTests[test])
			keep := -1
			if from, ok := tails[test]; ok {
				keep = from
			} else if failedPkgs[name] {
				keep = slices.IndexFunc(lines, goCrash.MatchString)
			}
			if keep >= 0 && slices.ContainsFunc(lines[keep:], isTestOutput) {
				fmt.Fprintf(&b, "\n%s %s (output of a test that did not fail)\n", compactPkg(name), test)
				writeTestLines(&b, lines[keep:])
				lines = slices.Concat(lines[:keep])
			}
			for _, l := range lines {
				if !isTestOutput(l) {
					continue
				}
				if t := strings.TrimSpace(l); errorLog.MatchString(t) && !seenLog[t] {
					seenLog[t] = true
					logs = append(logs, fmt.Sprintf("%s %s: %s", compactPkg(name), test, t))
					if len(logs) <= maxErrorLogs {
						continue
					}
				}
				omitted = append(omitted, compactPkg(name)+": "+strings.TrimSpace(l))
			}
		}
		// The lines stay when the marker would be no shorter than they are.
		if len(omitted) > 0 {
			note := fmt.Sprintf("%s [%d passing-test log lines omitted]", compactPkg(name), len(omitted))
			if kept := strings.Join(omitted, "\n"); len(kept) <= len(note) {
				note = kept
			}
			fmt.Fprintf(&b, "\n%s\n", note)
		}
		if len(verdict) > 0 {
			b.WriteByte('\n')
			for _, l := range verdict {
				fmt.Fprintf(&b, "  %s\n", l)
			}
		}
		// A failed package printed its own lines above.
		if failedPkgs[name] {
			continue
		}
		for _, t := range p.packageFailOutput {
			if errorLog.MatchString(t) && !seenLog[t] {
				seenLog[t] = true
				logs = append(logs, compactPkg(name)+": "+t)
			}
		}
	}
	if len(logs) > 0 {
		b.WriteString("\n\nerror logs outside failed tests:\n")
		for i, l := range logs {
			if i == maxErrorLogs {
				fmt.Fprintf(&b, "  … and %d more\n", len(logs)-maxErrorLogs)
				break
			}
			fmt.Fprintf(&b, "  %s\n", l)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// exitStatus matches the line go test prints for a binary's exit code.
var exitStatus = lazyre.New(`^exit status \d+$`)

// isPackageVerdict reports a line that states how a package ended.
func isPackageVerdict(line, pkg string) bool {
	return line == "FAIL" || strings.HasPrefix(line, "FAIL\t"+pkg) || exitStatus.MatchString(line)
}

// isSkipLine reports the line that names a skipped test.
func isSkipLine(line string) bool {
	return strings.HasPrefix(strings.TrimSpace(line), "--- SKIP")
}

// diedWithoutTrace reports that the test binary of a failed package did not
// finish normally and nothing shows why: a binary that finishes its tests with
// a failure prints a bare "FAIL" line, one that exits early (os.Exit, a failing
// TestMain) does not, and a crash prints its own trace.
func (p *pkgResult) diedWithoutTrace() bool {
	if slices.Contains(p.packageFailOutput, "FAIL") || slices.ContainsFunc(p.packageFailOutput, goCrash.MatchString) {
		return false
	}
	for _, output := range p.failedTests {
		if slices.ContainsFunc(testLines(output), goCrash.MatchString) {
			return false
		}
	}
	return true
}

// The output kept from passing tests of a package that died: the last lines of
// each, latest tests first, within one budget for the package.
const (
	diedTestLines    = 20
	diedPackageLines = 100
)

// tailStarts maps each passing test whose output is kept to the
// index of the first line kept.
func (p *pkgResult) tailStarts() map[string]int {
	starts := map[string]int{}
	room := diedPackageLines
	for i := len(p.order) - 1; i >= 0 && room > 0; i-- {
		test := p.order[i]
		if !p.finished[test] || p.seenFail[test] || p.skipped[test] {
			continue
		}
		lines := testLines(p.failedTests[test])
		from, n := len(lines), 0
		for from > 0 && n < min(diedTestLines, room) {
			from--
			if isTestOutput(lines[from]) {
				n++
			}
		}
		if n > 0 {
			starts[test] = from
			room -= n + 2 // its blank line and header
		}
	}
	return starts
}

// testLines splits one test's output events into lines.
func testLines(output []string) []string {
	if len(output) == 0 {
		return nil
	}
	return strings.Split(strings.TrimRight(strings.Join(output, ""), "\n"), "\n")
}

// isTestOutput reports that a line was written by the test rather than being
// one of the framing lines of a verbose run.
func isTestOutput(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && !isRunOrPassNoise(t) &&
		!strings.HasPrefix(t, "=== NAME") && !strings.HasPrefix(t, "--- SKIP")
}

// writeTestLines writes a test's block. A "=== RUN" or "--- PASS" line inside
// it belongs to a passing subtest and is not itself a diagnostic.
func writeTestLines(b *strings.Builder, lines []string) {
	for _, l := range lines {
		if !isRunOrPassNoise(l) {
			fmt.Fprintf(b, "    %s\n", strings.TrimSpace(l))
		}
	}
}

// isRunOrPassNoise reports a progress line of a verbose run.
func isRunOrPassNoise(line string) bool {
	t := strings.TrimSpace(line)
	return strings.HasPrefix(t, "=== RUN") ||
		strings.HasPrefix(t, "--- PASS") ||
		strings.HasPrefix(t, "=== PAUSE") ||
		strings.HasPrefix(t, "=== CONT")
}

// compactPkg shortens a package path to its last segment for readability.
func compactPkg(name string) string {
	name = strings.TrimSpace(name)
	if i := strings.LastIndex(name, " "); i >= 0 {
		name = name[:i] // drop a "[pkg.test]" suffix on a build path
	}
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		return name[i+1:]
	}
	return name
}
