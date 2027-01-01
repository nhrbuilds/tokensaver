package analyze

import (
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// Passing test lines go; suites, failures, console output and any line that
// reads as a failure stay.
func TestNpmTestDropsPassingLines(t *testing.T) {
	raw := "PASS src/a.test.js\n  ✓ renders (2 ms)\n  ✓ shows the error banner (3 ms)\n  ✓ totals (1 s)\n" +
		"  console.log\n    ✓ saved (2 items)\n\n" +
		"FAIL src/b.test.js\n  ● total › applies the coupon once\n\n    Expected: 4500\n    Received: 4000\n\n" +
		"      at Object.toBe (src/b.test.js:118:24)\n\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\nTests:       1 failed, 3 passed, 4 total\n"
	r := reduceNpmTest([]byte(raw))
	for _, gone := range []string{"renders (2 ms)", "totals (1 s)"} {
		if strings.Contains(r.Text, gone) {
			t.Errorf("kept %q", gone)
		}
	}
	for _, want := range []string{"PASS src/a.test.js", "shows the error banner", "✓ saved (2 items)", "applies the coupon once", "src/b.test.js:118:24", "1 failed, 3 passed"} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("missing %q in\n%s", want, r.Text)
		}
	}
	if missing := guard.Missing([]byte(raw), []byte(r.Text)); len(missing) > 0 || !r.Cut {
		t.Error(missing, r.Cut)
	}
}

// Console output can contain lines that look like a suite header or a
// passing test. They are application output and must survive.
func TestNpmTestPreservesConsoleOutputThatLooksLikeSuiteAndPass(t *testing.T) {
	raw := "PASS src/payment.test.js\n" +
		"  console.log\n" +
		"    PASS payment verification\n" +
		"    ✓ transaction accepted (12 ms)\n" +
		"\n" +
		"Test Suites: 1 passed, 1 total\n" +
		"Tests:       1 passed, 1 total\n"
	r := reduceNpmTest([]byte(raw))
	if r.Text == "" {
		t.Fatal("jest output was not recognized")
	}
	for _, want := range []string{
		"PASS src/payment.test.js",
		"console.log",
		"PASS payment verification",
		"✓ transaction accepted (12 ms)",
		"Test Suites: 1 passed, 1 total",
	} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("dropped %q in\n%s", want, r.Text)
		}
	}
}

// Only the pass list under a suite header is dropped. The same shape in
// console output or in a failure block is content.
func TestNpmTestKeepsCheckMarksOutsideThePassList(t *testing.T) {
	raw := "PASS src/a.test.js\n  cart\n    ✓ adds (2 ms)\n  console.log\n    ✓ uploaded report (12 ms)\n\n      at Object.log (src/a.js:3:1)\n\n" +
		"FAIL src/b.test.js\n  ✓ loads (1 ms)\n  ● banner › matches snapshot\n\n    - Snapshot\n    + Received\n\n      ✓ saved (3 ms)\n    - old\n    + new\n\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n"
	got := reduceNpmTest([]byte(raw)).Text
	for _, want := range []string{"✓ uploaded report (12 ms)", "✓ saved (3 ms)"} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped %q\n%s", want, got)
		}
	}
	for _, gone := range []string{"✓ adds", "✓ loads"} {
		if strings.Contains(got, gone) {
			t.Errorf("kept %q", gone)
		}
	}
}
