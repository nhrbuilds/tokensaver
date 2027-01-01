package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func mutationFixture(t *testing.T, family, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", family, name+".raw"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type mutationCase struct {
	name   string
	family string
	base   string
	old    string
	detail string
}

// TestCorrectnessMutationDetection mutates one diagnostic detail at a time and
// requires the loss to be either shown in the reduced text or caught by the
// guard. A mutation that passes both checks would be a silent loss.
func TestCorrectnessMutationDetection(t *testing.T) {
	mypy := mutationFixture(t, "mypy", "columns")
	eslint := mutationFixture(t, "eslint", "mixed")
	diff := mutationFixture(t, "git-diff", "show")
	pip := mutationFixture(t, "pip-list", "system")
	audit := mutationFixture(t, "npm-audit", "multi")
	kube := mutationFixture(t, "kubectl-logs", "crashloop")
	docker := mutationFixture(t, "docker-logs", "noisy")
	tree := mutationFixture(t, "tree", "project")
	ls := mutationFixture(t, "ls-recursive", "project")
	jest := jestReportJSON()
	pytest := pytestSample

	cases := []struct {
		mutationCase
		old string
	}{
		// Compiler diagnostic codes.
		{mutationCase{"mypy error code", "mypy", mypy, "", "[assignment]"}, "[return-value]"},
		{mutationCase{"tsc error code", "tsc", "src/app.ts(12,4): error TS2322: Type 'string' is not assignable to type 'number'.\nFound 1 error.\n", "", "TS2345"}, "TS2322"},
		// Failed test names.
		{mutationCase{"jest failed test name", "jest", jest, "", "grand total"}, "\"fullName\":\"total\",\"title\":\"total\""},
		{mutationCase{"pytest failed test name", "pytest", pytest, "", "test_crashed"}, "test_calc.py::test_total FAILED"},
		// Paths with line and column.
		{mutationCase{"mypy path", "mypy", mypy, "", "q.py:18:1"}, "m.py:18:1"},
		{mutationCase{"mypy line and column", "mypy", mypy, "", "m.py:28:12"}, "m.py:28:10"},
		{mutationCase{"eslint path", "eslint", eslint, "", "/tmp/e11/z.js"}, "/tmp/e11/a.js"},
		{mutationCase{"eslint line and column", "eslint", eslint, "", "2:9"}, "2:6"},
		{mutationCase{"docker path line column", "docker-logs", docker, "", "migrate.js:89:12"}, "migrate.js:88:11"},
		// Assertion expected and actual values.
		{mutationCase{"jest expected value", "jest", jest, "", "Expected: 401"}, "Expected: 400"},
		{mutationCase{"jest actual value", "jest", jest, "", "Received: 451"}, "Received: 450"},
		{mutationCase{"mypy expected type", "mypy", mypy, "", "got \"float\""}, "got \"int\""},
		{mutationCase{"pytest actual value", "pytest", pytest, "", "assert 451 == 400"}, "assert 450 == 400"},
		// Exceptions.
		{mutationCase{"pytest exception type", "pytest", pytest, "", "TypeError: receipt total wrong"}, "AssertionError: receipt total wrong"},
		{mutationCase{"kubectl panic", "kubectl-logs", kube, "", "invalid pointer dereference"}, "nil pointer dereference"},
		// Dependency and configuration values.
		{mutationCase{"pip dependency version", "pip-list", pip, "", "26.6.0"}, "black                         26.5.1"},
		{mutationCase{"npm dependency range", "npm-audit", audit, "", "<=4.17.99"}, "<=4.17.23"},
		{mutationCase{"kubectl connection value", "kubectl-logs", kube, "", "postgres://db:5433/shop"}, "postgres://db:5432/shop"},
		// Changed and deleted source lines.
		{mutationCase{"git diff changed line", "git-diff", diff, "", "edited later"}, "+line 3 edited again of the sample file"},
		{mutationCase{"git diff deleted line", "git-diff", diff, "", "three modified"}, "-line three changed of the sample file"},
		// Distinct diagnostic messages and rules.
		{mutationCase{"eslint rule id", "eslint", eslint, "", "no-shadow"}, "no-undef"},
		{mutationCase{"eslint message", "eslint", eslint, "", "'baz' is not defined"}, "'foo' is not defined"},
		{mutationCase{"eslint summary count", "eslint", eslint, "", "✖ 11 problems (9 errors, 1 warning)"}, "✖ 10 problems (9 errors, 1 warning)"},
		{mutationCase{"docker log message", "docker-logs", docker, "", "relation \"invoices\" already exists"}, "relation \"orders\" already exists"},
		{mutationCase{"tree file name", "tree", tree, "", "doc9.md"}, "doc8.md"},
		{mutationCase{"ls file name", "ls-recursive", ls, "", "fileX.go"}, "file1.go"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(tc.base, tc.old) {
				t.Fatalf("mutation setup: %q not found in fixture", tc.old)
			}
			replacement := tc.detail
			switch tc.name {
			case "jest failed test name":
				replacement = "\"fullName\":\"grand total\",\"title\":\"grand total\""
			case "pytest failed test name":
				replacement = "test_calc.py::test_crashed FAILED"
			case "pip dependency version":
				replacement = "black                         26.6.0"
			}
			raw := strings.Replace(tc.base, tc.old, replacement, 1)
			if raw == tc.base {
				t.Fatalf("mutation did not change the fixture")
			}
			res := ReduceForTest(tc.family, []byte(raw))
			catch := ""
			switch {
			case strings.Contains(res.Text, tc.detail):
				catch = "text"
			case res.Text == "":
				if guard.Hides([]byte(raw), []byte(res.Text)) {
					catch = "refusal+guard"
				} else {
					catch = "refusal"
				}
			case guard.Hides([]byte(raw), []byte(res.Text)):
				catch = "guard"
			}
			if catch == "" {
				t.Fatalf("mutation escaped validation: detail %q absent from text and guard reports no loss\n--- raw ---\n%s\n--- reduced ---\n%s",
					tc.detail, raw, res.Text)
			}
			t.Logf("mutation %q family=%s caught-by=%s", tc.name, tc.family, catch)
		})
	}
}

// TestCorrectnessCosmeticMutationNotDiagnostic changes a purely cosmetic line
// and checks it is not promoted to a diagnostic while still being preserved.
func TestCorrectnessCosmeticMutationNotDiagnostic(t *testing.T) {
	raw := mutationFixture(t, "git-diff", "show")
	if guard.HasDiagnostic([]byte(raw)) {
		t.Fatalf("fixture unexpectedly has a diagnostic")
	}
	const old = "lockfile update and edits"
	const changed = "lockfile update and edits v2"
	if !strings.Contains(raw, old) {
		t.Fatalf("cosmetic line not found")
	}
	mutated := strings.Replace(raw, old, changed, 1)
	if guard.HasDiagnostic([]byte(mutated)) {
		t.Fatalf("cosmetic mutation was treated as a diagnostic")
	}
	if got, want := guard.DiagnosticLines([]byte(mutated)), guard.DiagnosticLines([]byte(raw)); len(got) != len(want) {
		t.Fatalf("cosmetic mutation changed diagnostic lines: %q vs %q", got, want)
	}
	res := ReduceForTest("git-diff", []byte(mutated))
	if res.Text == "" {
		t.Fatal("cosmetic mutation made the reducer refuse")
	}
	if !strings.Contains(res.Text, changed) {
		t.Fatalf("cosmetic line was not preserved:\n%s", res.Text)
	}
	if guard.Hides([]byte(mutated), []byte(res.Text)) {
		t.Fatal("guard rejected the cosmetic reduction")
	}

	// A clean progress log stays diagnostic-free after a time detail changes.
	clean := "compiling package encoder\ncompiling package decoder\n"
	cleanMutation := "compiling package encoder\ncompiling package decoder in 0.3s\n"
	if guard.HasDiagnostic([]byte(clean)) || guard.HasDiagnostic([]byte(cleanMutation)) {
		t.Fatalf("a clean progress line was treated as a diagnostic")
	}
	if lines := guard.DiagnosticLines([]byte(cleanMutation)); len(lines) != 0 {
		t.Fatalf("clean mutation produced diagnostic lines: %q", lines)
	}
}
