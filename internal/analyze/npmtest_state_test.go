package analyze

import (
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// reduceNpmTestText fails when jest output is refused or every requested
// line is not present.
func reduceNpmTestText(t *testing.T, raw string) string {
	t.Helper()
	r := reduceNpmTest([]byte(raw))
	if r.Text == "" {
		t.Fatal("jest output was not recognized")
	}
	return r.Text
}

// Console output that prints a FAIL line and a timed checkmark is application
// text, not a suite boundary or a passing test.
func TestNpmTestPreservesConsoleOutputWithFail(t *testing.T) {
	raw := "PASS src/retry.test.js\n" +
		"  console.log\n" +
		"    FAIL retry scheduled\n" +
		"    ✓ retried after backoff (40 ms)\n" +
		"      at /app/node_modules/retry/index.js:1:1\n" +
		"\n" +
		"Test Suites: 1 passed, 1 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"FAIL retry scheduled",
		"✓ retried after backoff (40 ms)",
		"at /app/node_modules/retry/index.js:1:1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped console output %q in\n%s", want, got)
		}
	}
}

// Nested describe names do not stop the verbose list, and every passing
// entry under them is still dropped.
func TestNpmTestDropsNestedPassingList(t *testing.T) {
	raw := "PASS src/checkout.test.js\n" +
		"  checkout\n" +
		"    payment\n" +
		"      ✓ charges card (4 ms)\n" +
		"    ✓ applies coupon (2 ms)\n" +
		"  ✓ loads (1 ms)\n" +
		"\n" +
		"Test Suites: 1 passed, 1 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{"  checkout", "    payment"} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped suite name %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"✓ charges card", "✓ applies coupon", "✓ loads"} {
		if strings.Contains(got, gone) {
			t.Errorf("kept passing entry %q in\n%s", gone, got)
		}
	}
}

// Snapshot content is preserved verbatim, including timed checkmarks,
// source-looking lines and dependency-looking frames.
func TestNpmTestPreservesTimedCheckmarksInSnapshots(t *testing.T) {
	raw := "FAIL src/banner.test.js\n" +
		"  ● banner › matches snapshot\n" +
		"\n" +
		"    - Snapshot  - 1\n" +
		"    + Received  + 1\n" +
		"\n" +
		"      ✓ saved (3 ms)\n" +
		"    - old\n" +
		"    + new\n" +
		"      > 1 | snapshot line\n" +
		"      at /app/node_modules/render/index.js:1:1\n" +
		"\n" +
		"Test Suites: 1 failed, 1 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"● banner › matches snapshot",
		"- Snapshot  - 1",
		"+ Received  + 1",
		"✓ saved (3 ms)",
		"- old",
		"+ new",
		"> 1 | snapshot line",
		"at /app/node_modules/render/index.js:1:1",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped snapshot context %q in\n%s", want, got)
		}
	}
}

// A passing test whose name contains a diagnostic keyword is kept because the
// guard counts it.
func TestNpmTestKeepsDiagnosticPassingTestNames(t *testing.T) {
	raw := "PASS src/errors.test.js\n" +
		"  ✓ throws error on bad input (3 ms)\n" +
		"  ✓ reports failure details (2 ms)\n" +
		"  ✓ handles traceback gracefully (1 ms)\n" +
		"  ✓ renders page (4 ms)\n" +
		"\n" +
		"Test Suites: 1 passed, 1 total\n"
	r := reduceNpmTest([]byte(raw))
	if r.Text == "" {
		t.Fatal("jest output was not recognized")
	}
	for _, want := range []string{
		"throws error on bad input",
		"reports failure details",
		"handles traceback gracefully",
	} {
		if !strings.Contains(r.Text, want) {
			t.Errorf("dropped diagnostic test name %q in\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "renders page") {
		t.Errorf("kept plain passing entry in\n%s", r.Text)
	}
	if missing := guard.Missing([]byte(raw), []byte(r.Text)); len(missing) > 0 {
		t.Error("guard reports missing diagnostics:", missing)
	}
}

// Application and custom reporter lines around jest output are preserved. A
// PASS-looking line that does not name a file is not a suite header.
func TestNpmTestPreservesMixedApplicationOutput(t *testing.T) {
	raw := "booting payment service\n" +
		"PASS src/a.test.js\n" +
		"  ✓ real test (2 ms)\n" +
		"custom reporter: suite finished\n" +
		"PASS build complete\n" +
		"FAIL verification summary\n" +
		"Test Suites: 1 passed, 1 total\n" +
		"artifacts written to dist/\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"booting payment service",
		"custom reporter: suite finished",
		"PASS build complete",
		"FAIL verification summary",
		"Test Suites: 1 passed, 1 total",
		"artifacts written to dist/",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped application output %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ real test") {
		t.Errorf("kept passing test in\n%s", got)
	}
}

// Custom reporter output, including indented detail, survives between suites.
func TestNpmTestPreservesCustomReporterOutput(t *testing.T) {
	raw := "PASS src/a.test.js\n" +
		"  ✓ ok (1 ms)\n" +
		"reporter: 1 suite passed\n" +
		"  reporter indented detail\n" +
		"FAIL src/b.test.js\n" +
		"  ● b fails\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n" +
		"reporter summary: done\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"reporter: 1 suite passed",
		"  reporter indented detail",
		"● b fails",
		"reporter summary: done",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped reporter output %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ ok") {
		t.Errorf("kept passing test in\n%s", got)
	}
}

// An interrupted run without jest's summary is refused so the generic path
// prints the complete output. With a summary, the interrupted tail is kept.
func TestNpmTestHandlesInterruptedRun(t *testing.T) {
	raw := "PASS src/a.test.js\n" +
		"  ✓ ok (1 ms)\n" +
		"FAIL src/b.test.js\n" +
		"  ● test\n" +
		"    Expected: 1\n" +
		"    Received: 2\n"
	if r := reduceNpmTest([]byte(raw)); r.Text != "" || r.Cut {
		t.Fatalf("interrupted run without summary was claimed: %+v", r)
	}

	withTail := raw + "^C interrupted after failure\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n"
	got := reduceNpmTestText(t, withTail)
	for _, want := range []string{"Expected: 1", "Received: 2", "^C interrupted after failure"} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped interrupted-run line %q in\n%s", want, got)
		}
	}
}

// Several suites may be interleaved with worker output; each new suite header
// re-enters the listing without losing the previous suite's console output.
func TestNpmTestHandlesInterleavedSuitesAndLogs(t *testing.T) {
	raw := "PASS src/a.test.js\n" +
		"  console.log\n" +
		"    PASS nested verification\n" +
		"    ✓ nested output (9 ms)\n" +
		"PASS src/b.test.js\n" +
		"  ✓ b test (2 ms)\n" +
		"[worker] interleaved output\n" +
		"FAIL src/c.test.js\n" +
		"  ● c fails\n" +
		"    Expected: 1\n" +
		"    Received: 2\n" +
		"Test Suites: 1 failed, 2 passed, 3 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"PASS nested verification",
		"✓ nested output (9 ms)",
		"[worker] interleaved output",
		"● c fails",
		"Expected: 1",
		"Received: 2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped interleaved line %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ b test") {
		t.Errorf("kept passing test in\n%s", got)
	}
}

// Non-English test names and failure text are parsed the same way.
func TestNpmTestHandlesNonEnglishText(t *testing.T) {
	raw := "PASS src/payments.test.js\n" +
		"  ✓ 支払いを検証する (12 ms)\n" +
		"  ✓ проверяет оплату (3 ms)\n" +
		"  ✓ يتحقق من الدفع (5 ms)\n" +
		"\n" +
		"FAIL src/payments.test.js\n" +
		"  ● 支払い › 失敗\n" +
		"    Expected: 成功\n" +
		"    Received: 失敗\n" +
		"\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{"● 支払い › 失敗", "Expected: 成功", "Received: 失敗"} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped non-English failure %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"支払いを検証する", "проверяет оплату", "يتحقق من الدفع"} {
		if strings.Contains(got, gone) {
			t.Errorf("kept passing entry %q in\n%s", gone, got)
		}
	}
}

// ANSI colour around suite headers, checkmarks and summary lines is stripped
// before parsing, so the reduction still works.
func TestNpmTestHandlesAnsiColour(t *testing.T) {
	raw := "\x1b[32mPASS\x1b[39m src/a.test.js\n" +
		"  \x1b[32m✓\x1b[39m renders \x1b[2m(2 ms)\x1b[22m\n" +
		"\x1b[31mFAIL\x1b[39m src/b.test.js\n" +
		"  \x1b[31m●\x1b[39m fails\n" +
		"    \x1b[33mExpected:\x1b[39m 1\n" +
		"    \x1b[33mReceived:\x1b[39m 2\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n"
	got := reduceNpmTestText(t, raw)
	if strings.Contains(got, "\x1b[") {
		t.Errorf("ANSI escapes survived:\n%s", got)
	}
	if strings.Contains(got, "renders (2 ms)") {
		t.Errorf("kept coloured passing test in\n%s", got)
	}
	for _, want := range []string{"PASS src/a.test.js", "FAIL src/b.test.js", "● fails", "Expected: 1", "Received: 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped %q in\n%s", want, got)
		}
	}
}

// CRLF input reduces identically to LF input.
func TestNpmTestHandlesCRLF(t *testing.T) {
	lf := "PASS src/a.test.js\n" +
		"  ✓ renders (2 ms)\n" +
		"FAIL src/b.test.js\n" +
		"  ● fails\n" +
		"    Expected: 1\n" +
		"    Received: 2\n" +
		"Test Suites: 1 failed, 1 passed, 2 total\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	lfr := reduceNpmTest([]byte(lf))
	crlfr := reduceNpmTest([]byte(crlf))
	if lfr.Text == "" || crlfr.Text == "" {
		t.Fatal("jest output was not recognized")
	}
	if lfr.Text != crlfr.Text {
		t.Fatalf("CRLF changed the reduction:\nLF:\n%s\nCRLF:\n%s", lfr.Text, crlfr.Text)
	}
	if strings.Contains(crlfr.Text, "renders (2 ms)") {
		t.Errorf("kept passing test in CRLF output:\n%s", crlfr.Text)
	}
	if !strings.Contains(crlfr.Text, "Received: 2") {
		t.Errorf("dropped failure in CRLF output:\n%s", crlfr.Text)
	}
}

// Multiline expected and received values, including lines that look like
// source context or stack frames, are preserved whole.
func TestNpmTestPreservesMultilineAssertionValues(t *testing.T) {
	raw := "FAIL src/diff.test.js\n" +
		"  ● diff › compares multiline\n" +
		"\n" +
		"    Expected: \"first line\n" +
		"    > 1 | fake source echo\n" +
		"    at /app/node_modules/pkg/index.js:1:1\n" +
		"    last line\"\n" +
		"    Received: Array [\n" +
		"      \"a\",\n" +
		"      \"b\",\n" +
		"    ]\n" +
		"\n" +
		"    > 1 | const x = 1;\n" +
		"        |       ^\n" +
		"      at Object.<anonymous> (src/diff.test.js:1:1)\n" +
		"\n" +
		"Test Suites: 1 failed, 1 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"Expected: \"first line",
		"> 1 | fake source echo",
		"at /app/node_modules/pkg/index.js:1:1",
		"last line\"",
		"Received: Array [",
		"\"a\",",
		"\"b\",",
		"at Object.<anonymous> (src/diff.test.js:1:1)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped assertion value line %q in\n%s", want, got)
		}
	}
}

// Lines that merely resemble runner metadata are kept when their shape is
// ambiguous; only a verified passing entry is dropped.
func TestNpmTestPreservesAmbiguousLines(t *testing.T) {
	raw := "PASS src/a.test.js\n" +
		"  ✓ ok (2 ms)\n" +
		"  ✓ saved (2 items)\n" +
		"  ✓ no duration\n" +
		"  PASS payment verification\n" +
		"  FAIL retry scheduled\n" +
		"  console\n" +
		"Test Suites: 1 passed, 1 total\n"
	got := reduceNpmTestText(t, raw)
	for _, want := range []string{
		"✓ saved (2 items)",
		"✓ no duration",
		"  PASS payment verification",
		"  FAIL retry scheduled",
		"  console",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("dropped ambiguous line %q in\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ ok (2 ms)") {
		t.Errorf("kept verified passing entry in\n%s", got)
	}
}
