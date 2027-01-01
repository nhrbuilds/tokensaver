package analyze

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// The Jest report shape. Vitest writes the same structure through
// "vitest run --reporter=json", so one parser serves both.

type jestReport struct {
	NumPassedTests   int         `json:"numPassedTests"`
	NumFailedTests   int         `json:"numFailedTests"`
	NumPendingTests  int         `json:"numPendingTests"`
	NumTotalTests    int         `json:"numTotalTests"`
	NumFailedSuites  int         `json:"numFailedTestSuites"`
	NumRuntimeErrors int         `json:"numRuntimeErrorTestSuites"`
	TestResults      []jestSuite `json:"testResults"`
	Success          bool        `json:"success"`
}

type jestSuite struct {
	Name             string          `json:"name"`
	Status           string          `json:"status"`
	Message          string          `json:"message"`
	AssertionResults []jestAssertion `json:"assertionResults"`
	FailureMessage   string          `json:"failureMessage"`
}

type jestAssertion struct {
	Status          string   `json:"status"`
	FullName        string   `json:"fullName"`
	Title           string   `json:"title"`
	FailureMessages []string `json:"failureMessages"`
}

// reduceJestJSON parses a jest or vitest JSON report into a failure-focused
// summary. The report is already structured, so the reduction is exact: passing
// tests collapse to counts, every failing test keeps its full message, and every
// test that did not run keeps its name.
func reduceJestJSON(raw []byte) Result {
	trimmed := extractJSONObject(raw)
	if trimmed == nil {
		return Result{}
	}
	var rep jestReport
	if json.Unmarshal(trimmed, &rep) != nil {
		return Result{}
	}
	// A report with no suites is not ours (for example an unrelated JSON blob).
	if len(rep.TestResults) == 0 && rep.NumTotalTests == 0 {
		return Result{}
	}

	var b strings.Builder
	total := rep.NumTotalTests
	if total == 0 {
		total = rep.NumPassedTests + rep.NumFailedTests + rep.NumPendingTests
	}
	fmt.Fprintf(&b, "Tests: %d passed, %d failed, %d total", rep.NumPassedTests, rep.NumFailedTests, total)
	if rep.NumPendingTests > 0 {
		fmt.Fprintf(&b, " (%d skipped)", rep.NumPendingTests)
	}
	b.WriteByte('\n')

	failed := rep.NumFailedTests > 0 || rep.NumFailedSuites > 0 || rep.NumRuntimeErrors > 0
	sort.SliceStable(rep.TestResults, func(i, j int) bool { return rep.TestResults[i].Name < rep.TestResults[j].Name })
	for _, s := range rep.TestResults {
		var failedAsserts []jestAssertion
		var notRun strings.Builder
		for _, a := range s.AssertionResults {
			switch a.Status {
			case "failed":
				failedAsserts = append(failedAsserts, a)
			case "pending", "skipped", "todo", "disabled":
				fmt.Fprintf(&notRun, "  [%s] %s\n", strings.ToUpper(a.Status), firstNonEmpty(a.FullName, a.Title))
			}
		}
		// A suite whose assertions all passed but whose status is failed holds
		// a runtime or import error in Message; keep that whole.
		if len(failedAsserts) == 0 && s.Status == "failed" {
			failed = true
			fmt.Fprintf(&b, "\n%s [suite failed]\n", s.Name)
			for _, l := range strings.Split(strings.TrimSpace(firstNonEmpty(s.Message, s.FailureMessage)), "\n") {
				if t := strings.TrimRight(l, " \t"); t != "" {
					fmt.Fprintf(&b, "  %s\n", t)
				}
			}
			b.WriteString(notRun.String())
			continue
		}
		if len(failedAsserts) == 0 && notRun.Len() == 0 {
			continue
		}
		failed = failed || len(failedAsserts) > 0
		fmt.Fprintf(&b, "\n%s\n", s.Name)
		b.WriteString(notRun.String())
		for _, a := range failedAsserts {
			fmt.Fprintf(&b, "  [FAIL] %s\n", firstNonEmpty(a.FullName, a.Title))
			for _, msg := range a.FailureMessages {
				lines := strings.Split(strings.TrimSpace(msg), "\n")
				lines = trimStackFrames(lines)
				for _, l := range lines {
					// Jest prefixes each message line with two spaces and a
					// bullet; strip the leading "● name" header it repeats.
					t := strings.TrimSpace(l)
					if t == "" || strings.HasPrefix(t, "●") {
						continue
					}
					fmt.Fprintf(&b, "    %s\n", t)
				}
			}
		}
	}
	text := strings.TrimRight(b.String(), "\n")
	// The JSON report carries no faithful reconstruction of the human-
	// readable output the command also printed, so Full stays empty and the
	// caller keeps the bytes it captured for recall. Cut reflects only whether
	// this summary is smaller than those bytes, which the caller checks.
	return Result{Text: text, Cut: failed, Clean: !failed}
}

// extractJSONValue returns the first complete JSON value (object or array)
// inside raw, tolerating text around it: vitest prints "JSON report written
// to …" around its object, and a stray brace in a banner must not mislead the
// search. It decodes one value per opening delimiter so trailing text is
// ignored. The caller checks the value's own shape.
func extractJSONValue(raw []byte) []byte {
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '{', '[':
		default:
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(raw[i:]))
		var v json.RawMessage
		if err := dec.Decode(&v); err == nil && len(v) > 0 && v[0] == raw[i] {
			return v
		}
	}
	return nil
}

// extractJSONObject is extractJSONValue restricted to an object, for the
// reporters (jest, vitest, rspec, gcc SARIF) that emit one.
func extractJSONObject(raw []byte) []byte {
	v := extractJSONValue(raw)
	if len(v) == 0 || v[0] != '{' {
		return nil
	}
	return v
}

// trimStackFrames drops stack frames that point into dependencies or the
// runtime, which are noise for a reader who wants the assertion. A frame that
// names a project file survives, so the failing location is always kept.
func trimStackFrames(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "at ") && isDependencyFrame(t) {
			continue
		}
		out = append(out, l)
	}
	return out
}

// isDependencyFrame reports whether a stack frame is framework or runtime
// plumbing rather than a project file. Only dependency and Node-internal
// frames count: an "Object.<anonymous>" frame is how jest reports a test
// file's own location, and ESM and dist paths are project files in their
// projects, so none of those are dropped.
func isDependencyFrame(frame string) bool {
	for _, marker := range []string{
		"node_modules/", "node_modules\\", "internal/process/", "node:internal",
	} {
		if strings.Contains(frame, marker) {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
