package analyze

import (
	"strings"
)

// planCtest recognizes "ctest". ctest has no machine-readable stdout but its
// report is regular: a per-test progress list, a "tests passed" percentage
// line, and a "The following tests FAILED:" block. The reducer keeps the
// summary and the failed list and drops the progress lines.
func planCtest(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "ctest" {
		return Plan{}, false
	}
	return Plan{Name: "ctest", Argv: argv, Reduce: reduceCtest}, true
}

// reduceCtest parses ctest's text output. It keeps the failure block (the
// "The following tests FAILED:" list with each test's reason) and the final
// percentage line, and collapses the progress lines to that summary.
func reduceCtest(raw []byte) Result {
	lines := strings.Split(string(raw), "\n")

	var kept []string
	var summaryLine string
	sawCtest := false
	inFailed := false

	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasSuffix(t, "tests passed, ") || strings.Contains(t, "tests passed, ") &&
			strings.Contains(t, "tests failed out of"):
			sawCtest = true
			summaryLine = t
			continue
		case strings.HasSuffix(t, "Test project ") || strings.HasPrefix(t, "Test project "):
			sawCtest = true
			continue
		case strings.HasPrefix(t, "Test #") || strings.HasSuffix(t, ".........   Passed") ||
			strings.Contains(t, "Passed") && strings.Contains(t, "sec"):
			sawCtest = true
			continue
		case strings.HasPrefix(t, "The following tests FAILED:"):
			sawCtest = true
			inFailed = true
			kept = append(kept, t)
			continue
		case strings.HasPrefix(t, "Errors while running CTest"):
			continue
		}
		if inFailed {
			if t == "" {
				continue
			}
			kept = append(kept, "  "+t)
			continue
		}
		// Anything between tests that is not a progress line and not blank is
		// kept, so a compiler or configure error is never dropped.
		if t != "" && !strings.Contains(t, "Test #") {
			if strings.Contains(t, "Error") || strings.Contains(t, "error") || strings.Contains(t, "FAILED") || strings.Contains(t, "***") {
				kept = append(kept, line)
			}
		}
	}

	if !sawCtest {
		return Result{}
	}

	var b strings.Builder
	if summaryLine != "" {
		b.WriteString(summaryLine)
		b.WriteByte('\n')
	}
	if body := strings.Join(kept, "\n"); strings.TrimSpace(body) != "" {
		b.WriteByte('\n')
		b.WriteString(body)
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	return Result{Text: text, Cut: strings.Contains(text, "FAILED")}
}
