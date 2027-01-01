package analyze

import (
	"fmt"
	"strings"

	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planPytest recognizes "pytest" and "python -m pytest" and parses the
// runner's text as printed. No traceback flag is injected: a CLI flag would
// override the project's configured style, and the reducer keeps the
// failure section in whatever form pytest prints it. There is no built-in
// JSON reporter on stdout, so the result is parsed as text.
func planPytest(argv []string) (Plan, bool) {
	_, ok := pytestIndex(argv)
	if !ok {
		return Plan{}, false
	}
	// --collect-only, --co and --fixtures print a listing, not a run;
	// parsing it as results would report "0 passed, 0 failed".
	if hasFlag(argv, "--collect-only", "--co", "--fixtures", "--fixtures-per-test", "--markers", "--help", "--version") {
		return Plan{}, false
	}
	// No traceback flag is injected: a CLI flag would override the project's
	// configured style, and the reducer keeps the failure section in
	// whatever form pytest prints it.
	return Plan{Name: "pytest", Argv: argv, Reduce: reducePytest}, true
}

// pytestIndex reports whether argv runs pytest, and where the pytest word sits
// so the flag can be inserted after it.
func pytestIndex(argv []string) (int, bool) {
	switch baseName(argv[0]) {
	case "pytest":
		return 0, true
	case "python", "python3", "py":
		// "python -m pytest …"
		if len(argv) >= 3 && argv[1] == "-m" && argv[2] == "pytest" {
			return 2, true
		}
	}
	return 0, false
}

var pytestPass = lazyre.New(`^.+::.+\sPASSED(?:\s+\[\s*\d+%\])?$`)

// reducePytest parses pytest's verbose text. It keeps the failure section and
// the short summary, and collapses the per-test "PASSED" progress lines to a
// count. pytest writes no machine-readable reconstruction, so Full stays empty
// and the caller keeps the captured bytes for recall.
func reducePytest(raw []byte) Result {
	text := string(raw)
	lines := strings.Split(text, "\n")

	passCount, failCount, skipCount, errorCount := 0, 0, 0, 0
	sawPytest := false
	inFailures := false
	inShortSummary := false
	crashed := false
	var kept []string

	for _, line := range lines {
		t := strings.TrimSpace(line)
		// After a crash header outside the report sections the rest of the
		// output is the crash: its stack uses none of pytest's markers, so
		// every line is kept.
		if !crashed && !inFailures && !inShortSummary && isCrashHeader(t) {
			crashed = true
		}
		if crashed {
			kept = append(kept, line)
			continue
		}
		switch {
		case isPytestRule(t, "test session starts"):
			sawPytest = true
			continue
		case isPytestRule(t, "FAILURES"):
			inFailures = true
			kept = append(kept, line)
			continue
		case isPytestRule(t, "ERRORS"):
			// Collection and fixture errors have their own section; its
			// traceback is the diagnosis and is kept whole.
			inFailures = true
			kept = append(kept, line)
			continue
		case isPytestRule(t, "short test summary info"):
			inFailures = false
			inShortSummary = true
			continue
		case isPytestRule(t, "passed") || isPytestRule(t, "failed") || isPytestRule(t, "error"):
			// Keep the exact failure counts, duration and any extra outcomes.
			if guard.HasDiagnostic([]byte(t)) || strings.Contains(t, "warn") || strings.Contains(t, "xfail") || strings.Contains(t, "xpass") {
				kept = append(kept, line)
			}
			if n, ok := parsePytestCounts(t); ok {
				passCount, failCount, skipCount, errorCount = n[0], n[1], n[2], n[3]
				sawPytest = true
			}
			continue
		}

		if !inFailures && !inShortSummary {
			// Only a complete passing progress record is disposable. Preserve
			// warnings, custom plugin output, skip reasons and partial reports.
			switch {
			case pytestPass.MatchString(t):
				passCount++
				continue
			case strings.Contains(t, " FAILED ") || strings.HasSuffix(t, "FAILED"):
				failCount++
			case strings.Contains(t, " SKIPPED ") || strings.HasSuffix(t, "SKIPPED"):
				skipCount++
			case strings.Contains(t, " ERROR ") || strings.HasSuffix(t, "ERROR"):
				errorCount++
			}
			if t != "" {
				kept = append(kept, line)
			}
			continue
		}

		// Inside the failure body or the short summary: keep every line that
		// is not a pure decoration rule, so no diagnostic is lost. A rule is
		// made only of "=", "-" and "_" (and spaces); a line that names the
		// test ("___ test_total ___") or labels a section ("--- Captured
		// stderr call ---") carries information and is kept.
		if isDecoration(t) {
			continue
		}
		kept = append(kept, line)
	}

	if !sawPytest {
		return Result{}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "pytest: %d passed, %d failed", passCount, failCount)
	if skipCount > 0 {
		fmt.Fprintf(&b, ", %d skipped", skipCount)
	}
	if errorCount > 0 {
		fmt.Fprintf(&b, ", %d errors", errorCount)
	}
	b.WriteByte('\n')
	if body := strings.TrimSpace(strings.Join(kept, "\n")); body != "" {
		b.WriteString("\n")
		b.WriteString(body)
		b.WriteByte('\n')
	}
	summary := strings.TrimRight(b.String(), "\n")
	if strings.TrimSpace(summary) == "" {
		return Result{}
	}
	return Result{Text: summary, Cut: failCount+errorCount > 0}
}

// isPytestRule reports whether a line is a section rule (a run of "=" at both
// ends) that contains want. pytest uses "=" rules for section headers
// ("test session starts", "FAILURES") but "_" rules around individual test
// names, so the two never collide.
func isPytestRule(line, want string) bool {
	return strings.HasPrefix(line, "=") && strings.Contains(line, want)
}

// isCrashHeader reports whether a line starts a crash report: the interpreter
// or pytest itself died, or a traceback was printed outside a report section.
// The header can follow progress output on the same line ("test_x.py .Fatal
// Python error: Aborted").
func isCrashHeader(line string) bool {
	for _, h := range []string{
		"Fatal Python error", "Windows fatal exception", "Segmentation fault",
		"INTERNALERROR>", "Traceback (most recent call last)",
	} {
		if strings.Contains(line, h) {
			return true
		}
	}
	return false
}

// isDecoration reports whether a line is only made of rule characters, so it
// carries no text. Section labels wrapped in dashes ("--- Captured stderr
// call ---") contain letters and are therefore kept.
func isDecoration(line string) bool {
	if line == "" {
		return true
	}
	for _, r := range line {
		switch r {
		case '=', '-', '_', ' ':
		default:
			return false
		}
	}
	return true
}

// parsePytestCounts reads the "N passed, M failed in Xs" line and returns
// [passed, failed, skipped, errors].
func parsePytestCounts(line string) ([4]int, bool) {
	var out [4]int
	l := strings.ToLower(line)
	// The line must carry an outcome word and a duration to avoid matching a
	// test name.
	if !strings.Contains(l, " in ") || !strings.Contains(l, "passed") &&
		!strings.Contains(l, "failed") && !strings.Contains(l, "error") {
		return out, false
	}
	fields := strings.Fields(strings.Trim(line, "= "))
	for i := 0; i+1 < len(fields); i++ {
		n := 0
		if _, err := fmt.Sscanf(fields[i], "%d", &n); err != nil {
			continue
		}
		switch strings.Trim(fields[i+1], ",") {
		case "passed":
			out[0] = n
		case "failed":
			out[1] = n
		case "skipped":
			out[2] = n
		case "error", "errors":
			out[3] = n
		}
	}
	return out, true
}

// firstLine returns s up to its first newline, for banner checks.
