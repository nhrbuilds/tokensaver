package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// ── go test ───────────────────────────────────────────────────────────────

func evLine(action, pkg, test, output string) string {
	var b strings.Builder
	b.WriteString(`{"Action":"` + action + `"`)
	if pkg != "" {
		b.WriteString(`,"Package":"` + pkg + `"`)
	}
	if test != "" {
		b.WriteString(`,"Test":"` + test + `"`)
	}
	if output != "" {
		b.WriteString(`,"Output":` + jsonString(output))
	}
	b.WriteString("}")
	return b.String()
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func stream(lines ...string) []byte {
	return []byte(strings.Join(lines, "\n") + "\n")
}

func TestPlanGoTestInjectsJSON(t *testing.T) {
	// Runs without -v, and runs whose result the summary cannot hold, keep
	// the command as written.
	for _, line := range []string{
		"go test ./...",
		"go test -v=false ./...",
		"go test -v -list . ./...",
		"go test -v -bench=. ./...",
	} {
		if p, ok := Analyze(strings.Fields(line)); ok {
			t.Fatalf("%q rewritten to %q", line, strings.Join(p.Argv, " "))
		}
	}
	// A user who asked for -json gets the JSON back untouched.
	if _, ok := Analyze([]string{"go", "test", "-json", "./..."}); ok {
		t.Fatal("user -json must not be replaced by a summary")
	}
	p, ok := Analyze([]string{"go", "test", "-v", "./..."})
	if !ok {
		t.Fatal("verbose go test must be recognized")
	}
	if got := strings.Join(p.Argv, " "); got != "go test -json -v ./..." {
		t.Fatalf("argv = %q", got)
	}
	if _, ok := Analyze([]string{"go", "test", "-json", "./..."}); ok {
		t.Fatal("a user-chosen -json must be honored, not summarized")
	}
	if _, ok := Analyze([]string{"go", "test", "-v", "-c", "-o", "x", "."}); ok {
		t.Fatal("go test -c must not be rewritten: it prints no events")
	}
	if p, ok := Analyze([]string{"cargo", "test"}); !ok || p.Name != "cargo-test" {
		t.Fatalf("cargo test must be claimed by its own analyzer, got ok=%v name=%q", ok, p.Name)
	}
}

func TestReduceGoTestKeepsCoverage(t *testing.T) {
	res := reduceGoTestJSON(stream(
		`{"Action":"run","Package":"x/a","Test":"TestA"}`,
		`{"Action":"output","Package":"x/a","Test":"TestA","Output":"=== RUN   TestA\n"}`,
		`{"Action":"pass","Package":"x/a","Test":"TestA"}`,
		`{"Action":"output","Package":"x/a","Output":"coverage: 50.0% of statements\n"}`,
		`{"Action":"output","Package":"x/a","Output":"ok  \tx/a\t0.004s\tcoverage: 50.0% of statements\n"}`,
		`{"Action":"pass","Package":"x/a"}`,
	))
	if got := strings.Count(res.Text, "a coverage: 50.0% of statements"); got != 1 {
		t.Fatalf("coverage line kept %d times:\n%s", got, res.Text)
	}
}

func TestReduceGoTestReconstructsEveryByte(t *testing.T) {
	raw := stream(
		evLine("start", "p", "", ""),
		evLine("output", "p", "TestA", "=== RUN   TestA\n"),
		evLine("output", "p", "TestA", "--- PASS: TestA (0.00s)\n"),
		evLine("output", "p", "TestB", "RAW-STDERR\n"),
		evLine("output", "p", "TestB", "    x_test.go:9: got 1 want 2\n"),
		evLine("output", "p", "TestB", "--- FAIL: TestB (0.00s)\n"),
		evLine("fail", "p", "TestB", ""),
		evLine("output", "p", "", "FAIL\n"),
		evLine("fail", "p", "", ""),
	)
	res := ReduceForTest("go-test", raw)
	want := "=== RUN   TestA\n--- PASS: TestA (0.00s)\nRAW-STDERR\n    x_test.go:9: got 1 want 2\n--- FAIL: TestB (0.00s)\nFAIL\n"
	if res.Full != want {
		t.Fatalf("reconstruction:\n got %q\nwant %q", res.Full, want)
	}
}

func TestReduceGoTestKeepsTheBuriedFailure(t *testing.T) {
	var lines []string
	lines = append(lines, evLine("start", "big", "", ""))
	for i := 0; i < 400; i++ {
		name := fmt.Sprintf("TestCart/case%03d", i)
		lines = append(lines,
			evLine("output", "big", name, "=== RUN   "+name+"\n"),
			evLine("output", "big", name, "--- PASS: "+name+" (0.00s)\n"),
			evLine("pass", "big", name, ""),
		)
	}
	lines = append(lines,
		evLine("output", "big", "TestCart/case211", "=== RUN   TestCart/case211\n"),
		evLine("output", "big", "TestCart/case211", "    cart.go:72:9: got 6119 want 4229\n"),
		evLine("output", "big", "TestCart/case211", "--- FAIL: TestCart/case211 (0.00s)\n"),
		evLine("fail", "big", "TestCart/case211", ""),
	)
	for i := 400; i < 800; i++ {
		name := fmt.Sprintf("TestCart/case%03d", i)
		lines = append(lines,
			evLine("output", "big", name, "=== RUN   "+name+"\n"),
			evLine("output", "big", name, "--- PASS: "+name+" (0.00s)\n"),
			evLine("pass", "big", name, ""),
		)
	}
	lines = append(lines, evLine("fail", "big", "", ""))

	res := ReduceForTest("go-test", stream(lines...))
	for _, needle := range []string{"TestCart/case211", "cart.go:72:9: got 6119 want 4229"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("the buried failure lost %q:\n%s", needle, res.Text)
		}
		if !strings.Contains(res.Full, needle) {
			t.Fatalf("the reconstruction lost %q", needle)
		}
	}
	if !res.Cut {
		t.Fatal("a summary that drops PASS lines must report Cut")
	}
	if len(res.Text) >= len(res.Full)/10 {
		t.Fatalf("summary not reduced enough: %d of %d", len(res.Text), len(res.Full))
	}
	if strings.Count(res.Text, "[FAIL]") != 1 {
		t.Fatalf("expected exactly one [FAIL] block:\n%s", res.Text)
	}
}

func TestReduceGoTestBuildFailure(t *testing.T) {
	raw := stream(
		`{"Action":"build-output","ImportPath":"p [p.test]","Output":"# p [p.test]\n"}`,
		`{"Action":"build-output","ImportPath":"p [p.test]","Output":"x.go:2:31: cannot use s (variable of type string) as int value\n"}`,
		`{"Action":"build-fail","ImportPath":"p [p.test]"}`,
		evLine("output", "p", "", "FAIL\tp [build failed]\n"),
		evLine("fail", "p", "", ""),
	)
	res := ReduceForTest("go-test", raw)
	if !strings.Contains(res.Text, "x.go:2:31") {
		t.Fatalf("build error lost:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "# p [p.test]") {
		t.Fatalf("build banner not stripped:\n%s", res.Text)
	}
}

func TestReduceGoTestRejectsNonEventInput(t *testing.T) {
	for _, in := range []string{"just some text\n", "", "ok  \tp\t0.1s\n"} {
		res := ReduceForTest("go-test", []byte(in))
		if res.Text != "" || res.Full != "" {
			t.Fatalf("non-event input was claimed: %+v", res)
		}
	}
}

func TestReduceGoTestKeepsRawStderrLineOutsideEvents(t *testing.T) {
	raw := []byte(evLine("output", "p", "TestA", "=== RUN   TestA\n") + "\n" +
		"BARE-STDERR-LINE\n" +
		evLine("output", "p", "TestA", "--- PASS: TestA (0.00s)\n") + "\n")
	res := ReduceForTest("go-test", raw)
	if !strings.Contains(res.Full, "BARE-STDERR-LINE") {
		t.Fatalf("a bare stderr line was dropped: %q", res.Full)
	}
}

// ── jest / vitest ─────────────────────────────────────────────────────────

func jestReportJSON() string {
	return `{"numPassedTests":1,"numFailedTests":1,"numPendingTests":0,"numTotalTests":2,
"numFailedTestSuites":1,"numPassedTestSuites":0,"success":false,
"testResults":[
 {"name":"/x/calc.test.js","status":"failed","message":"","assertionResults":[
   {"status":"passed","fullName":"filler","title":"filler"},
   {"status":"failed","fullName":"total","title":"total","failureMessages":[
     "Error: expect(received).toBe(expected)\n\nExpected: 400\nReceived: 450\n\n  at Object.toBe (calc.test.js:5:33)"]}
 ]}
]}`
}

func TestReduceJestKeepsFailureAndCounts(t *testing.T) {
	res := ReduceForTest("jest", []byte(jestReportJSON()))
	if !strings.Contains(res.Text, "1 passed, 1 failed") {
		t.Fatalf("count line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"total", "Expected: 400", "Received: 450", "calc.test.js:5:33"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("jest summary dropped %q:\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "filler") {
		t.Fatalf("passing test should collapse:\n%s", res.Text)
	}
}

func TestReduceJestRejectsForeignJSON(t *testing.T) {
	for _, in := range []string{`{"foo":1}`, `not json`, `{"testResults":[]}`} {
		if r := ReduceForTest("jest", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}

func TestReduceJestToleratesBanner(t *testing.T) {
	// vitest prints a banner line before the JSON object on stderr.
	res := ReduceForTest("jest", []byte("JSON report written to /tmp/x.json\n"+jestReportJSON()))
	if !strings.Contains(res.Text, "1 failed") {
		t.Fatalf("banner-before-json not handled:\n%s", res.Text)
	}
}

func TestPlanJestAndVitest(t *testing.T) {
	p, ok := Analyze([]string{"jest", "calc.test.js"})
	if !ok || strings.Join(p.Argv, " ") != "jest --json calc.test.js" {
		t.Fatalf("jest plan: %v %q", ok, strings.Join(p.Argv, " "))
	}
	p, ok = Analyze([]string{"npx", "jest"})
	if !ok || strings.Join(p.Argv, " ") != "npx jest --json" {
		t.Fatalf("npx jest plan: %v %q", ok, strings.Join(p.Argv, " "))
	}
	if _, ok := Analyze([]string{"jest", "--json"}); ok {
		t.Fatal("a user-chosen --json must be honored, not summarized")
	}
	p, ok = Analyze([]string{"vitest", "run"})
	if !ok || !p.ReportFile {
		t.Fatalf("vitest plan must use a report file: %v %+v", ok, p)
	}
	if joined := strings.Join(p.Argv, " "); !strings.Contains(joined, "--reporter=json") {
		t.Fatalf("vitest plan missing json reporter: %q", joined)
	}
	if !HasReportToken(p.Argv) {
		t.Fatalf("vitest plan must carry the report token: %q", strings.Join(p.Argv, " "))
	}
	sub := SubstituteReport(p.Argv, "/tmp/rep.json")
	if HasReportToken(sub) || !strings.Contains(strings.Join(sub, " "), "/tmp/rep.json") {
		t.Fatalf("report token not substituted: %q", strings.Join(sub, " "))
	}
	// A bare vitest watches; it must never be rewritten.
	if _, ok := Analyze([]string{"vitest"}); ok {
		t.Fatal("bare vitest must not be rewritten")
	}
	// An explicit reporter is honored: the analyzer stands down.
	if _, ok := Analyze([]string{"vitest", "run", "--reporter=json"}); ok {
		t.Fatal("explicit --reporter must be honored, not summarized")
	}
}

// ── pytest ────────────────────────────────────────────────────────────────

const pytestSample = `============================= test session starts ==============================
platform linux -- Python 3.14.10, pytest-9.2.0
rootdir: /tmp/pyproj
collecting ... collected 2 items

test_calc.py::test_filler PASSED                                         [ 50%]
test_calc.py::test_total FAILED                                          [100%]

=================================== FAILURES ===================================
__________________________________ test_total __________________________________

    def test_total():
>       assert total([1,2,3], 100, 50) == 400, "receipt total wrong"
E       AssertionError: receipt total wrong
E       assert 450 == 400

test_calc.py:8: AssertionError
----------------------------- Captured stderr call -----------------------------
note: reading config
=========================== short test summary info ============================
FAILED test_calc.py::test_total - AssertionError: receipt total wrong
========================= 1 failed, 1 passed in 0.01s ==========================
`

func TestReducePytestKeepsFailure(t *testing.T) {
	res := ReduceForTest("pytest", []byte(pytestSample))
	if !strings.Contains(res.Text, "1 passed, 1 failed") {
		t.Fatalf("count line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"receipt total wrong", "assert 450 == 400", "Captured stderr", "note: reading config", "test_calc.py:8"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("pytest summary dropped %q:\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "test_filler PASSED") {
		t.Fatalf("passing test lines should collapse:\n%s", res.Text)
	}
}

func TestReducePytestRejectsNonPytest(t *testing.T) {
	for _, in := range []string{"", "hello\nworld\n", "1 failed\n"} {
		if r := ReduceForTest("pytest", []byte(in)); r.Text != "" {
			t.Fatalf("non-pytest input claimed: %q", r.Text)
		}
	}
}

func TestPlanPytest(t *testing.T) {
	// The project's own traceback style is never overridden.
	p, ok := Analyze([]string{"pytest", "-v"})
	if !ok || strings.Join(p.Argv, " ") != "pytest -v" {
		t.Fatalf("pytest plan: %v %q", ok, strings.Join(p.Argv, " "))
	}
	p, ok = Analyze([]string{"python3", "-m", "pytest"})
	if !ok || strings.Join(p.Argv, " ") != "python3 -m pytest" {
		t.Fatalf("python -m pytest plan: %v %q", ok, strings.Join(p.Argv, " "))
	}
	if _, ok := Analyze([]string{"pytest", "--collect-only"}); ok {
		t.Fatal("--collect-only prints a listing, not a run")
	}
	if _, ok := Analyze([]string{"pytest", "--tb=line"}); !ok {
		t.Fatal("existing --tb must be honored")
	}
	if _, ok := Analyze([]string{"python3", "script.py"}); ok {
		t.Fatal("a plain python script must not be claimed")
	}
}

// ── cargo test ────────────────────────────────────────────────────────────

const cargoSample = `   Compiling d v0.1.0
    Finished test [unoptimized] target(s) in 0.3s
     Running unittests src/lib.rs (target/debug/deps/d-abc)

running 2 tests
test tests::filler ... ok
test tests::total_is_wrong ... FAILED

failures:

---- tests::total_is_wrong stdout ----
note: reading config

thread 'tests::total_is_wrong' panicked at src/lib.rs:12:9:
assertion ` + "`" + `left == right` + "`" + ` failed: receipt total wrong
  left: 450
 right: 400

failures:
    tests::total_is_wrong

test result: FAILED. 1 passed; 1 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s

error: test failed, to rerun pass ` + "`" + `--lib` + "`" + `
`

func TestReduceCargoTestKeepsPanic(t *testing.T) {
	res := ReduceForTest("cargo-test", []byte(cargoSample))
	if !strings.Contains(res.Text, "1 passed; 1 failed") {
		t.Fatalf("result line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"total_is_wrong", "receipt total wrong", "left: 450", "src/lib.rs:12:9", "note: reading config"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("cargo summary dropped %q:\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "test tests::filler ... ok") {
		t.Fatalf("passing test should collapse:\n%s", res.Text)
	}
}

func TestReduceCargoTestRejectsNonCargo(t *testing.T) {
	for _, in := range []string{"", "some output\n", "test foo ... ok\n"} {
		if r := ReduceForTest("cargo-test", []byte(in)); r.Text != "" {
			t.Fatalf("non-cargo input claimed: %q", r.Text)
		}
	}
}

func TestPlanCargoTest(t *testing.T) {
	p, ok := Analyze([]string{"cargo", "test"})
	if !ok || p.Name != "cargo-test" {
		t.Fatalf("cargo test plan: %v %v", ok, p)
	}
	if p, ok := Analyze([]string{"cargo", "build"}); !ok || p.Name != "cargo-build" {
		t.Fatalf("cargo build must be claimed by the build analyzer: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"cargo", "fetch"}); ok {
		t.Fatal("cargo fetch produces no diagnostics and must not be claimed")
	}
	if _, ok := Analyze([]string{"cargo", "test", "--", "--nocapture"}); !ok {
		t.Fatal("cargo test args after -- must still be recognized")
	}
}

// Fuzz progress is the result of a fuzz run, so the command stays as written.
func TestGoTestFuzzIsNotRewritten(t *testing.T) {
	for _, flag := range []string{"-fuzz", "--fuzz", "-test.fuzz", "--test.fuzz"} {
		for _, args := range [][]string{{flag, "FuzzX"}, {flag + "=FuzzX"}} {
			argv := append([]string{"go", "test", "-v"}, args...)
			if p, ok := Analyze(argv); ok {
				t.Errorf("%v rewritten to %v", argv, p.Argv)
			}
		}
	}
}
