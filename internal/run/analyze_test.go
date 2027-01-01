package run

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// needGo skips on a machine without the Go toolchain the analyzer drives.
func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain: %v", err)
	}
}

// writeFailingModule creates a module where many subtests pass and one named
// test fails deep in the run, so a summary that dropped it would be caught.
func writeFailingModule(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.21\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "m.go"), []byte("package m\n\nfunc Add(a, b int) int { return a + b }\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("package m\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n")
	b.WriteString("func TestFiller(t *testing.T) {\n")
	for i := 0; i < 200; i++ {
		b.WriteString("\tt.Run(\"case\", func(t *testing.T) { _ = Add(1, 1) })\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func TestBuriedFailure(t *testing.T) {\n")
	b.WriteString("\tos.Stderr.WriteString(\"note: reading config\\n\")\n")
	b.WriteString("\tif got, want := 6119, 4229; got != want {\n")
	b.WriteString("\t\tt.Fatalf(\"receipt total: got %d want %d\", got, want)\n\t}\n}\n")
	if err := os.WriteFile(filepath.Join(dir, "m_test.go"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The analyzer path must exit non-zero on a failing run, keep the failing
// test and its message verbatim, and keep the full output recoverable.
func TestRunGoTestAnalyzerKeepsTheFailure(t *testing.T) {
	needGo(t)
	dir := writeFailingModule(t)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	// Start clean so the module builds once and the timing is stable.
	s, err := Command(context.Background(), []string{"go", "test", "-v", "./..."}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 1 || !s.Failed {
		t.Fatalf("a failing test must fail the run: %+v", s)
	}
	body := out.String()
	for _, needle := range []string{"TestBuriedFailure", "got 6119 want 4229", "note: reading config"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("the summary dropped %q:\n%s", needle, body)
		}
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
	if !s.Stored || s.ID == "" {
		t.Fatalf("a cut summary must offer recall: %+v", s)
	}
	// The recall entry must hold the command's own text, so the failing test
	// is retrievable in full.
	_, raw, err := o.Store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "receipt total: got 6119 want 4229") {
		t.Fatal("the recall entry lost the failure detail")
	}
	if !strings.Contains(string(raw), "--- PASS") {
		t.Fatal("the recall entry is not the complete verbose output")
	}
}

// A passing verbose run reduces to a count while still offering the full log.
func TestRunGoTestAnalyzerPassingRun(t *testing.T) {
	needGo(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module p\n\ngo 1.21\n"), 0600)
	os.WriteFile(filepath.Join(dir, "p_test.go"), []byte(
		"package p\n\nimport \"testing\"\n\nfunc TestA(t *testing.T){ t.Log(\"ok\") }\nfunc TestB(t *testing.T){}\n"), 0600)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"go", "test", "-v", "./..."}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 0 {
		t.Fatalf("exit %d", s.Exit)
	}
	if !strings.Contains(out.String(), "2 passed, 0 failed") {
		t.Fatalf("summary line wrong:\n%s", out.String())
	}
	if s.Returned >= s.Original {
		t.Fatalf("a passing verbose run should still shrink: %+v", s)
	}
}

// The kill switch leaves the command on the generic path, so the verbose
// frames survive.
func TestRunAnalyzeKillSwitch(t *testing.T) {
	needGo(t)
	dir := writeFailingModule(t)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	t.Setenv("TOKENSAVER_ANALYZE", "off")
	if _, err := Command(context.Background(), []string{"go", "test", "-v", "./..."}, o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "--- PASS") {
		t.Fatal("the kill switch must leave the verbose output intact")
	}
}

// A tiny passing run whose summary would be larger than the raw output must
// fall back to the raw bytes, never print something bigger.
func TestRunAnalyzerNeverWorse(t *testing.T) {
	needGo(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module q\n\ngo 1.21\n"), 0600)
	os.WriteFile(filepath.Join(dir, "q_test.go"), []byte("package q\n\nimport \"testing\"\n\nfunc TestA(t *testing.T){}\n"), 0600)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"go", "test", "-v", "-run", "TestA", "./..."}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Returned > s.Original {
		t.Fatalf("returned %d for %d raw bytes", s.Returned, s.Original)
	}
	if int64(out.Len()) != s.Returned {
		t.Fatalf("wrote %d but summary says %d", out.Len(), s.Returned)
	}
}

// needTool skips unless the named test runner is on PATH, so the suite still
// passes on a machine that only has Go installed.
func needTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("no %s: %v", name, err)
	}
	return p
}

// A tsc shim proves the text-parsing compiler analyzer keeps every diagnostic
// where the shipped filter would cap. The shim ignores its flags and prints tsc
// shaped diagnostics, so no TypeScript install is needed.
func TestRunTscAnalyzerKeepsEveryError(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	var shim strings.Builder
	shim.WriteString("#!/bin/sh\n")
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&shim, "printf \"big.ts(%d,14): error TS2322: Type 'string' is not assignable to type 'number'.\\\\n\"\n", i+1)
	}
	shim.WriteString("exit 2\n")
	if err := os.WriteFile(filepath.Join(dir, "tsc"), []byte(shim.String()), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"tsc"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "tsc" {
		t.Fatalf("filter = %q, want tsc (the builtin filter must yield)", s.Filter)
	}
	if s.Exit != 2 {
		t.Fatalf("exit %d, want 2", s.Exit)
	}
	body := out.String()
	if !strings.Contains(body, "big.ts(1-150)") || !strings.Contains(body, "(×150)") {
		t.Fatalf("the 150 errors were not folded into one line naming the range:\n%s", body)
	}
}

// A runner that writes its report to a file (vitest) is driven through the
// report-file path: the shim here mimics vitest by printing a banner to stdout
// and writing JSON to the --outputFile it is handed. The reduction must come
// from the file, so the banner cannot corrupt it, and the console output must
// still be what recall stores.
func TestRunReportFileAnalyzer(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	// The shim ignores every flag except --outputFile= and writes a fixed
	// vitest-shaped report there, then prints console output the way vitest
	// does: a per-test progress list, a failure detail block, and a banner
	// that would corrupt a report written to the same stream.
	var shim strings.Builder
	shim.WriteString("#!/bin/sh\n")
	shim.WriteString("for a in \"$@\"; do\n  case \"$a\" in --outputFile=*) out=\"${a#--outputFile=}\";; esac\ndone\n")
	shim.WriteString("printf ' RUN  v5.1.2 /tmp\\n\\n'\n")
	shim.WriteString("printf ' ❯ calc.test.js (2 tests | 1 failed)\\n   ✓ filler\\n   × total\\n\\n'\n")
	shim.WriteString("for i in $(seq 1 60); do printf '  console progress line %s\\n' \"$i\"; done\n")
	shim.WriteString("printf ' FAIL  calc.test.js > total\\nAssertionError: expected 450 to be 400\\n- Expected\\n+ Received\\n\\n ❯ calc.test.js:207:33\\n'\n")
	shim.WriteString("printf 'JSON report written to %s\\n' \"$out\"\n")
	shim.WriteString("cat > \"$out\" <<'JSON'\n")
	shim.WriteString(`{"numPassedTests":1,"numFailedTests":1,"numPendingTests":0,"numTotalTests":2,"testResults":[{"name":"` + dir + `/calc.test.js","status":"failed","message":"","assertionResults":[{"status":"passed","fullName":"filler","title":"filler"},{"status":"failed","fullName":"total","title":"total","failureMessages":["AssertionError: expected 450 to be 400\n    at ` + dir + `/calc.test.js:207:33"]}]}]}`)
	shim.WriteString("\nJSON\nexit 1\n")
	if err := os.WriteFile(filepath.Join(dir, "vitest"), []byte(shim.String()), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"vitest", "run"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 1 {
		t.Fatalf("exit %d", s.Exit)
	}
	if s.Filter != "vitest" {
		t.Fatalf("filter = %q, want vitest", s.Filter)
	}
	body := out.String()
	for _, needle := range []string{"1 passed, 1 failed", "total", "expected 450 to be 400", "calc.test.js:207:33"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("report-file summary dropped %q:\n%s", needle, body)
		}
	}
	// The console progress lines and banner must not appear: the summary came
	// from the report file, not from the captured console output.
	for _, leaked := range []string{"console progress line", "JSON report written to"} {
		if strings.Contains(body, leaked) {
			t.Fatalf("console output %q leaked into the summary:\n%s", leaked, body)
		}
	}
}

// A real pytest run must reduce to a failure summary that keeps the failing
// test's file:line, its assertion and any captured stderr, and must keep the
// exit code.
func TestRunPytestAnalyzerKeepsTheFailure(t *testing.T) {
	python := needTool(t, "python3")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "calc.py"),
		[]byte("def total(items, cents, fee):\n    return sum(cents + fee for _ in items)\n"), 0600)
	var b strings.Builder
	b.WriteString("import sys\nimport pytest\nfrom calc import total\n\n")
	b.WriteString("def test_filler():\n    assert True\n\n")
	b.WriteString("def test_total(capsys):\n    print(\"note: reading config\", file=sys.stderr)\n")
	b.WriteString("    assert total([1,2,3], 100, 50) == 400, \"receipt total wrong\"\n")
	os.WriteFile(filepath.Join(dir, "test_calc.py"), []byte(b.String()), 0600)
	t.Chdir(dir)
	// pytest may live in the user site directory, which a temporary HOME
	// hides. Carry it explicitly so the test does not depend on the real home.
	if site, err := exec.Command(python, "-c", "import site;print(site.getusersitepackages())").Output(); err == nil {
		t.Setenv("PYTHONPATH", strings.TrimSpace(string(site)))
	}
	if err := exec.Command(python, "-c", "import pytest").Run(); err != nil {
		t.Skipf("pytest not importable: %v", err)
	}
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{python, "-m", "pytest", "test_calc.py"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 1 || !s.Failed {
		t.Fatalf("a failing test must fail the run: %+v", s)
	}
	body := out.String()
	for _, needle := range []string{"receipt total wrong", "test_calc.py:", "1 passed", "note: reading config"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("the pytest summary dropped %q:\n%s", needle, body)
		}
	}
	if strings.Contains(body, "test_filler PASSED") {
		t.Fatalf("passing test lines should collapse:\n%s", body)
	}
	if !s.Stored {
		t.Fatalf("a cut summary must offer recall: %+v", s)
	}
}

// A real rspec run (when present) must reduce through its report file: the
// failing example, its location and its exception message survive, and the
// console progress output is the recall source.
func TestRunRspecAnalyzerKeepsTheFailure(t *testing.T) {
	rspec := needTool(t, "rspec")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "calc.rb"),
		[]byte("def total(items, cents, fee)\n  items.length * (cents + fee)\nend\n"), 0600)
	os.MkdirAll(filepath.Join(dir, "spec"), 0755)
	var b strings.Builder
	b.WriteString("require_relative '../calc'\n\n")
	b.WriteString("RSpec.describe 'total' do\n  it('uses the fee once') do\n")
	b.WriteString("    $stderr.puts 'note: reading config'\n")
	b.WriteString("    expect(total([1,2,3],100,50)).to eq(400)\n  end\nend\n")
	os.WriteFile(filepath.Join(dir, "spec", "calc_spec.rb"), []byte(b.String()), 0600)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{rspec}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 1 || s.Filter != "rspec" {
		t.Fatalf("expected a failing rspec run: %+v", s)
	}
	body := out.String()
	for _, needle := range []string{"uses the fee once", "calc_spec.rb:", "expected: 400", "got: 450"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("the rspec summary dropped %q:\n%s", needle, body)
		}
	}
	// The console output (the source of recall) must be the progress form, not
	// the JSON report.
	_, raw, err := o.Store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "example") || !strings.Contains(string(raw), "Failed examples:") {
		t.Fatalf("recall did not keep the console progress output:\n%s", raw)
	}
}

// A real phpunit run (when present) must reduce through its JUnit report.
func TestRunPhpunitAnalyzerKeepsTheFailure(t *testing.T) {
	phpunit := needTool(t, "phpunit")
	if _, err := exec.Command(phpunit, "--version").Output(); err != nil {
		t.Skipf("phpunit not runnable: %v", err)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "calc.php"),
		[]byte("<?php\nfunction total($items,$cents,$fee){return count($items)*($cents+$fee);}\n"), 0600)
	os.WriteFile(filepath.Join(dir, "CalcTest.php"), []byte(
		"<?php\nuse PHPUnit\\Framework\\TestCase;\nrequire_once __DIR__.'/calc.php';\n"+
			"final class CalcTest extends TestCase {\n"+
			"  public function testTotal(): void {\n"+
			"    fwrite(STDERR, \"note: reading config\\n\");\n"+
			"    $this->assertSame(400, total([1,2,3],100,50));\n  }\n}\n"), 0600)
	os.WriteFile(filepath.Join(dir, "phpunit.xml"), []byte(
		"<?xml version=\"1.0\"?>\n<phpunit bootstrap=\"calc.php\"><testsuites><testsuite name=\"all\">"+
			"<file>CalcTest.php</file></testsuite></testsuites></phpunit>\n"), 0600)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{phpunit}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 1 || s.Filter != "phpunit" {
		t.Fatalf("expected a failing phpunit run: %+v", s)
	}
	body := out.String()
	for _, needle := range []string{"testTotal", "450 is identical to 400", "CalcTest.php:"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("the phpunit summary dropped %q:\n%s", needle, body)
		}
	}
}
