package analyze

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planDotnetTest recognizes "dotnet test" and asks for a TRX report in a
// temporary file. The console keeps its own summary, which recall stores; the
// TRX file gives the exact failures and their stack traces.
func planDotnetTest(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "dotnet" {
		return Plan{}, false
	}
	if len(argv) < 2 {
		return Plan{}, false
	}
	switch argv[1] {
	case "test":
		// A user-chosen logger is honored: parse the captured console output.
		if hasFlag(argv, "--logger") || hasFlag(argv, "-l") {
			return Plan{Name: "dotnet-test", Argv: argv, Reduce: reduceDotnetConsole}, true
		}
		out := insertArg(argv, 2, "--logger")
		out = insertArg(out, 3, "trx;LogFileName="+ReportArg)
		return Plan{Name: "dotnet-test", Argv: out, ReportFile: true, Reduce: reduceDotnetTRX}, true
	case "build":
		// No flag is injected: MSBuild writes its diagnostics as text, which
		// stays the recall source. The shipped dotnet-build filter caps at 40
		// lines and would drop most of a large error set.
		return Plan{Name: "dotnet-build", Argv: argv, Reduce: reduceDotnetBuild}, true
	}
	return Plan{}, false
}

// dotnetDiag matches an MSBuild diagnostic line as the console prints it:
// "/src/C.cs(3,31): error CS0029: message [/src/p.csproj]". The trailing
// project path is optional and captured so it can be trimmed from the message.
// The (?m) flag lets the whole-text gate match a line inside multi-line output.
var dotnetDiag = lazyre.New(`(?m)^(.*?)\((\d+),(\d+)\): (error|warning) ([A-Z]+\d+): (.*?)(\s*\[[^\]]*\])?$`)

// dotnetCounter matches the indented totals MSBuild ends with, which belong
// to the run and not to the diagnostic above them.
var dotnetCounter = lazyre.New(`^\s+\d+ (Warning|Error)\(s\)`)

// reduceDotnetBuild parses MSBuild text diagnostics. Identical diagnostics that
// repeat collapse to one line naming the line range and the count; the
// "N Error(s)" summary and any other non-diagnostic line are kept, because a
// restore or project-level failure is a real reason the build stopped.
func reduceDotnetBuild(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !dotnetDiag.MatchString(text) {
		return Result{}
	}

	type diag struct {
		file  string
		first int
		last  int
		col   int
		sev   string
		code  string
		msg   string
		count int
	}
	var out []string
	index := map[string]*diag{}
	pointers := map[string]int{}
	render := func(d *diag) string {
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
		return line
	}

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		m := dotnetDiag.FindStringSubmatch(line)
		if m == nil {
			t := strings.TrimSpace(line)
			if t == "" {
				continue
			}
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		lineNo, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		msg := strings.TrimSpace(m[6])
		key := m[1] + "\x00" + m[4] + "\x00" + m[5] + "\x00" + msg
		alone := continued(lines[i+1:], func(next string) bool {
			return dotnetDiag.MatchString(next) || dotnetCounter.MatchString(next)
		}, nil)
		if d := index[key]; !alone && d != nil && col == d.col && lineNo >= d.last && lineNo <= d.last+1 {
			d.count++
			if lineNo > d.last {
				d.last = lineNo
			}
			if lineNo < d.first {
				d.first = lineNo
			}
			out[pointers[key]] = render(d)
			continue
		}
		d := &diag{file: m[1], first: lineNo, last: lineNo, col: col, sev: m[4], code: m[5], msg: msg, count: 1}
		if !alone {
			index[key], pointers[key] = d, len(out)
		}
		out = append(out, render(d))
	}

	if len(out) == 0 {
		return Result{}
	}
	body := strings.TrimRight(strings.Join(out, "\n"), "\n")
	return Result{Text: body, Cut: true}
}

// trxTestRun is the subset of the Visual Studio TRX format this analyzer reads.
type trxTestRun struct {
	XMLName  xml.Name `xml:"TestRun"`
	Counters struct {
		Total   int `xml:"total,attr"`
		Passed  int `xml:"passed,attr"`
		Failed  int `xml:"failed,attr"`
		Error   int `xml:"error,attr"`
		Skipped int `xml:"notExecuted,attr"`
	} `xml:"ResultSummary>Counters"`
	Results []trxResult `xml:"Results>UnitTestResult"`
}

type trxResult struct {
	TestName string `xml:"testName,attr"`
	Outcome  string `xml:"outcome,attr"`
	Output   struct {
		ErrorInfo struct {
			Message    string `xml:"Message"`
			StackTrace string `xml:"StackTrace"`
		} `xml:"ErrorInfo"`
		StdOut string `xml:"StdOut"`
	} `xml:"Output"`
}

// reduceDotnetTRX parses a dotnet TRX report. Passing tests collapse to the
// counters; every failed test keeps its name, message, first stack frame and
// captured standard output.
func reduceDotnetTRX(raw []byte) Result {
	i := strings.Index(string(raw), "<TestRun")
	if i < 0 {
		return Result{}
	}
	var run trxTestRun
	if xml.Unmarshal(raw[i:], &run) != nil {
		return Result{}
	}
	if run.Counters.Total == 0 && len(run.Results) == 0 {
		return Result{}
	}

	var b strings.Builder
	passed, failures, skipped, other := 0, 0, 0, 0
	for _, r := range run.Results {
		switch strings.ToLower(r.Outcome) {
		case "passed":
			passed++
		case "notexecuted", "skipped":
			skipped++
		case "failed", "error", "timeout", "aborted":
			failures++
		default:
			other++
		}
	}
	failed := max(failures, run.Counters.Failed+run.Counters.Error)
	passed = max(passed, run.Counters.Passed)
	skipped = max(skipped, run.Counters.Skipped)
	total := max(run.Counters.Total, len(run.Results))
	other = max(other, total-passed-failed-skipped)
	if passed+failed+skipped+other > total {
		return Result{}
	}
	fmt.Fprintf(&b, "dotnet test: %d passed, %d failed, %d total", passed, failed, total)
	if other > 0 {
		fmt.Fprintf(&b, ", %d other or unknown", other)
	}
	if skipped > 0 {
		fmt.Fprintf(&b, ", %d skipped", skipped)
	}
	b.WriteByte('\n')
	for _, r := range run.Results {
		switch strings.ToLower(r.Outcome) {
		case "passed":
			continue
		case "failed":
			fmt.Fprintf(&b, "\n  [FAIL] %s\n", r.TestName)
		default:
			fmt.Fprintf(&b, "\n  [%s] %s\n", r.Outcome, r.TestName)
		}
		msg := strings.TrimSpace(r.Output.ErrorInfo.Message)
		for _, l := range strings.Split(msg, "\n") {
			if t := strings.TrimRight(l, " \t"); t != "" {
				fmt.Fprintf(&b, "    %s\n", t)
			}
		}
		// The first stack frame names the failing line in the project.
		if st := strings.TrimSpace(r.Output.ErrorInfo.StackTrace); st != "" {
			fmt.Fprintf(&b, "    %s\n", strings.TrimSpace(strings.Split(st, "\n")[0]))
		}
		if so := strings.TrimSpace(r.Output.StdOut); so != "" {
			for _, l := range strings.Split(so, "\n") {
				if t := strings.TrimRight(l, " \t"); t != "" {
					fmt.Fprintf(&b, "    %s\n", t)
				}
			}
		}
	}
	text := strings.TrimRight(b.String(), "\n")
	return Result{Text: text, Cut: failed > 0 || other > 0 || run.Counters.Total > 1, Clean: failed == 0 && other == 0}
}

// dotnetSkips matches a total that counts at least one skipped test.
var dotnetSkips = lazyre.New(`Skipped:\s+[1-9]`)

// reduceDotnetConsole parses dotnet's own console output when the user chose a
// logger, so the reduction still applies. It keeps the failing and skipped test
// blocks and the final totals.
func reduceDotnetConsole(raw []byte) Result {
	lines := strings.Split(string(raw), "\n")
	var kept []string
	sawDotnet := false
	inFailure := false

	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case (strings.HasPrefix(t, "Failed ") || strings.HasPrefix(t, "Skipped ")) && strings.Contains(t, "["):
			sawDotnet = true
			inFailure = true
			kept = append(kept, "  "+t)
			continue
		case strings.HasPrefix(t, "Total tests:") || strings.HasPrefix(t, "Passed:") ||
			strings.HasPrefix(t, "Failed:") || strings.HasPrefix(t, "Skipped:") || strings.HasPrefix(t, "Test Run"):
			sawDotnet = true
			inFailure = false
			kept = append(kept, t)
			continue
		case strings.HasPrefix(t, "Failed!") || strings.HasPrefix(t, "Passed!"):
			sawDotnet = true
			// The one-line total is kept when it counts skipped tests.
			if dotnetSkips.MatchString(t) {
				inFailure = false
				kept = append(kept, t)
			}
			continue
		}
		if inFailure {
			if t == "" {
				continue
			}
			kept = append(kept, "    "+t)
		}
	}

	if !sawDotnet {
		return Result{}
	}
	text := strings.TrimRight(strings.Join(kept, "\n"), "\n")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	return Result{Text: text, Cut: true}
}
