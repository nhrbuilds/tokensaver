package analyze

import (
	"strings"
	"testing"
)

// ── rspec ─────────────────────────────────────────────────────────────────

const rspecReportJSON = `{
  "version": "3.13.7",
  "examples": [
    {"id":"./spec/calc_spec.rb[1:1]","description":"passes","full_description":"p000 passes","status":"passed","file_path":"./spec/calc_spec.rb","line_number":3},
    {"id":"./spec/calc_spec.rb[101:1]","description":"uses the fee once","full_description":"total uses the fee once","status":"failed","file_path":"./spec/calc_spec.rb","line_number":404,
     "exception":{"class":"RSpec::Expectations::ExpectationNotMetError","message":"\nexpected: 400\n     got: 450\n\n(compared using ==)\n","backtrace":["./spec/calc_spec.rb:406:in block (2 levels) in <top (required)>"]}}
  ],
  "summary": {"duration":0.01,"example_count":101,"failure_count":1,"pending_count":0,"errors_outside_of_examples_count":0},
  "summary_line": "101 examples, 1 failure"
}`

func TestReduceRspecKeepsFailure(t *testing.T) {
	res := ReduceForTest("rspec", []byte(rspecReportJSON))
	if !strings.Contains(res.Text, "101 examples, 1 failures") {
		t.Fatalf("count line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"total uses the fee once", "calc_spec.rb:404", "expected: 400", "got: 450", "block (2 levels)"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("rspec summary dropped %q:\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "p000 passes") {
		t.Fatalf("passing example should collapse:\n%s", res.Text)
	}
}

func TestReduceRspecRejectsForeignJSON(t *testing.T) {
	for _, in := range []string{`{"foo":1}`, `not json`, `{"examples":[],"summary":{"example_count":0}}`} {
		if r := ReduceForTest("rspec", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}

func TestPlanRspec(t *testing.T) {
	p, ok := Analyze([]string{"rspec"})
	if !ok || !p.ReportFile {
		t.Fatalf("rspec plan must use a report file: %v %+v", ok, p)
	}
	joined := strings.Join(p.Argv, " ")
	if !strings.Contains(joined, "--format=progress") {
		t.Fatalf("rspec must keep the progress formatter on the console: %q", joined)
	}
	if !strings.Contains(joined, "--format=json") || !HasReportToken(p.Argv) {
		t.Fatalf("rspec plan missing json report: %q", joined)
	}
	if p, ok := Analyze([]string{"bundle", "exec", "rspec"}); !ok || p.Name != "rspec" {
		t.Fatalf("bundle exec rspec not recognized: %v %+v", ok, p)
	}
	// A user-chosen formatter is honored: the plan parses the captured output
	// and never injects a second formatter or a report file.
	p, ok = Analyze([]string{"rspec", "--format", "doc"})
	if !ok || p.ReportFile {
		t.Fatalf("user-chosen formatter must not be overridden: %v %+v", ok, p)
	}
	if strings.Join(p.Argv, " ") != "rspec --format doc" {
		t.Fatalf("argv was rewritten: %q", strings.Join(p.Argv, " "))
	}
}

// ── phpunit ───────────────────────────────────────────────────────────────

const phpunitXML = `<?xml version="1.0" encoding="UTF-8"?>
<testsuites>
  <testsuite name="/tmp/phpproj/phpunit.xml" tests="51" assertions="51" errors="0" failures="1" skipped="0">
    <testsuite name="all" tests="51" assertions="51" errors="0" failures="1" skipped="0">
      <testsuite name="CalcTest" file="/tmp/phpproj/tests/CalcTest.php" tests="51" failures="1">
        <testcase name="testP000" file="/tmp/phpproj/tests/CalcTest.php" line="7" class="CalcTest" classname="CalcTest" assertions="1"/>
        <testcase name="testTotal" file="/tmp/phpproj/tests/CalcTest.php" line="58" class="CalcTest" classname="CalcTest" assertions="1">
          <failure type="PHPUnit\Framework\ExpectationFailedException">CalcTest::testTotal
Failed asserting that 450 is identical to 400.

/tmp/phpproj/tests/CalcTest.php:61</failure>
        </testcase>
      </testsuite>
    </testsuite>
  </testsuite>
</testsuites>`

func TestReducePhpunitKeepsFailure(t *testing.T) {
	res := ReduceForTest("phpunit", []byte(phpunitXML))
	if !strings.Contains(res.Text, "1 passed, 1 failed") {
		t.Fatalf("count line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"CalcTest::testTotal", "Failed asserting that 450 is identical to 400", "tests/CalcTest.php:61"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("phpunit summary dropped %q:\n%s", needle, res.Text)
		}
	}
	if strings.Contains(res.Text, "testP000") {
		t.Fatalf("passing case should collapse:\n%s", res.Text)
	}
}

func TestReducePhpunitErrorKept(t *testing.T) {
	// An error element is a failure too.
	raw := `<testsuites><testsuite name="s"><testcase name="t" file="f.php" line="3" classname="C"><error type="E">Boom\nf.php:9</error></testcase></testsuite></testsuites>`
	res := ReduceForTest("phpunit", []byte(raw))
	if !strings.Contains(res.Text, "Boom") || !strings.Contains(res.Text, "[FAIL]") {
		t.Fatalf("error not kept:\n%s", res.Text)
	}
}

func TestReducePhpunitRejectsConsole(t *testing.T) {
	if r := ReduceForTest("phpunit", []byte("PHPUnit 13.5.4\n...F\nFAILURES!\nTests: 51, Failures: 1.\n")); r.Text != "" {
		t.Fatalf("console output claimed as a report: %q", r.Text)
	}
}

func TestPlanPhpunit(t *testing.T) {
	for _, argv := range [][]string{{"phpunit"}, {"vendor/bin/phpunit"}, {"php", "vendor/bin/phpunit"}} {
		p, ok := Analyze(argv)
		if !ok || !p.ReportFile {
			t.Fatalf("phpunit plan for %v must use a report file: %v %+v", argv, ok, p)
		}
		if !strings.Contains(strings.Join(p.Argv, " "), "--log-junit") || !HasReportToken(p.Argv) {
			t.Fatalf("phpunit plan missing --log-junit: %q", strings.Join(p.Argv, " "))
		}
	}
	if _, ok := Analyze([]string{"phpunit", "--log-junit", "x.xml"}); !ok {
		t.Fatal("a user-chosen --log-junit must still be recognized")
	}
}

// ── dotnet test ───────────────────────────────────────────────────────────

const dotnetTRX = `<?xml version="1.0" encoding="UTF-8"?>
<TestRun xmlns="http://microsoft.com/schemas/VisualStudio/TeamTest/2010">
  <Results>
    <UnitTestResult testName="Dnproj.FillerTests.P000" outcome="Passed"/>
    <UnitTestResult testName="Dnproj.CalcTests.TotalUsesTheFeeOnce" outcome="Failed">
      <Output>
        <ErrorInfo>
          <Message>Assert.Equal() Failure
Expected: 400
Actual:   450</Message>
          <StackTrace>   at Dnproj.CalcTests.TotalUsesTheFeeOnce() in /tmp/dnproj/UnitTest1.cs:line 15
   at System.Reflection.MethodBaseInvoker.InvokeWithNoArgs(Object obj)</StackTrace>
        </ErrorInfo>
        <StdOut>note: reading config</StdOut>
      </Output>
    </UnitTestResult>
  </Results>
  <ResultSummary><Counters total="101" passed="100" failed="1" error="0"/></ResultSummary>
</TestRun>`

func TestReduceDotnetTRXKeepsFailure(t *testing.T) {
	res := ReduceForTest("dotnet-test", []byte(dotnetTRX))
	if !strings.Contains(res.Text, "100 passed, 1 failed, 101 total") {
		t.Fatalf("count line missing:\n%s", res.Text)
	}
	for _, needle := range []string{"TotalUsesTheFeeOnce", "Expected: 400", "Actual:   450", "UnitTest1.cs:line 15"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("dotnet summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The framework stack frames below the project line are dropped.
	if strings.Contains(res.Text, "MethodBaseInvoker") {
		t.Fatalf("framework stack frame kept:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "FillerTests.P000") {
		t.Fatalf("passing test should collapse:\n%s", res.Text)
	}
}

func TestReduceDotnetTRXRejectsConsole(t *testing.T) {
	if r := ReduceForTest("dotnet-test", []byte("Starting test execution...\nTotal tests: 101\n")); r.Text != "" {
		t.Fatalf("console output claimed as TRX: %q", r.Text)
	}
}

func TestPlanDotnetTest(t *testing.T) {
	p, ok := Analyze([]string{"dotnet", "test"})
	if !ok || !p.ReportFile {
		t.Fatalf("dotnet test must use a report file: %v %+v", ok, p)
	}
	if !strings.Contains(strings.Join(p.Argv, " "), "trx;LogFileName=") || !HasReportToken(p.Argv) {
		t.Fatalf("dotnet plan missing trx logger: %q", strings.Join(p.Argv, " "))
	}
	// dotnet build has its own analyzer, distinct from the test one.
	if p, ok := Analyze([]string{"dotnet", "build"}); !ok || p.Name != "dotnet-build" {
		t.Fatalf("dotnet build must be claimed by the build analyzer: %v %q", ok, p.Name)
	}
	if _, ok := Analyze([]string{"dotnet", "test", "--logger", "console"}); !ok {
		t.Fatal("a user-chosen logger must still be recognized")
	}
}

// ── ctest ─────────────────────────────────────────────────────────────────

const ctestOut = `Test project /tmp/ct/build
    Start 1: pass1
1/2 Test #1: pass1 ............................   Passed    0.01 sec
    Start 2: fail1
2/2 Test #2: fail1 ............................***Failed    0.01 sec

50% tests passed, 1 tests failed out of 2

Total Test time (real) =   0.02 sec

The following tests FAILED:
	  2 - fail1 (Failed)
Errors while running CTest
`

func TestReduceCtestKeepsFailure(t *testing.T) {
	res := ReduceForTest("ctest", []byte(ctestOut))
	if !strings.Contains(res.Text, "1 tests failed out of 2") {
		t.Fatalf("summary line missing:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "fail1 (Failed)") {
		t.Fatalf("failed test missing:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "Test #1") || strings.Contains(res.Text, "Passed    0.01 sec") {
		t.Fatalf("progress lines should collapse:\n%s", res.Text)
	}
}

func TestReduceCtestRejectsNonCtest(t *testing.T) {
	if r := ReduceForTest("ctest", []byte("hello\nworld\n")); r.Text != "" {
		t.Fatalf("non-ctest output claimed: %q", r.Text)
	}
}

func TestPlanCtest(t *testing.T) {
	if p, ok := Analyze([]string{"ctest", "--output-on-failure"}); !ok || p.Name != "ctest" {
		t.Fatalf("ctest must be recognized: %v %+v", ok, p)
	}
	// ctest is never rewritten: there is no report file or flag to add.
	if p, _ := Analyze([]string{"ctest", "--output-on-failure"}); p.ReportFile {
		t.Fatalf("ctest must not request a report file: %+v", p)
	}
}
