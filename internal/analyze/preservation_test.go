package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreserveOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, raw, keep, reject string
		fn                      func([]byte) Result
	}{
		{"phpunit", `<testsuites><testsuite><testcase name="s"><skipped/></testcase><testcase name="f"><failure message="missing cart"/></testcase></testsuite></testsuites>`, "missing cart", "1 passed", reducePhpunitXML},
		{"trx", `<TestRun><Results><UnitTestResult testName="s" outcome="NotExecuted"/></Results><ResultSummary><Counters total="1"/></ResultSummary></TestRun>`, "skipped", "[FAIL]", reduceDotnetTRX},
		{"jest", `{"numTotalTests":2,"numFailedTests":1,"testResults":[{"name":"shared.js","status":"passed"},{"name":"shared.js","status":"failed","message":"missing item"}]}`, "missing item", "0 total", reduceJestJSON},
		{"ansible", "TASK [run]\nfatal: [host]: FAILED! => {\n \"msg\": \"missing file\"\n}\nPLAY RECAP", "missing file", "ok:", reduceAnsible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := tc.fn([]byte(tc.raw))
			if !strings.Contains(out.Text, tc.keep) || strings.Contains(out.Text, tc.reject) {
				t.Fatal(out.Text)
			}
		})
	}
}

func TestSparseDiagnostics(t *testing.T) {
	data := "a.ts(2,4): error TS2304: Missing\na.ts(30,5): error TS2304: Missing\na.ts(90,4): error TS2304: Missing\n"
	out := reduceTsc([]byte(data))
	if !strings.Contains(out.Text, "(30,5)") || strings.Contains(out.Text, "2-90") {
		t.Fatal(out.Text)
	}
}

func TestUnknownTrxAndNestedAnsible(t *testing.T) {
	r := reduceDotnetTRX([]byte(`<TestRun><Results><UnitTestResult testName="incomplete" outcome="NotRunnable"/></Results></TestRun>`))
	if r.Clean || !strings.Contains(r.Text, "[NotRunnable] incomplete") || strings.Contains(r.Text, "skipped") {
		t.Fatal(r)
	}
	r = reduceAnsible([]byte("TASK [run]\nok: [slot] => {\n \"child\": {\"s\": \"}\"}\n}\nfatal: [slot]: missing item\nPLAY RECAP\n"))
	if !strings.Contains(r.Text, "missing item") || strings.Contains(r.Text, "child") {
		t.Fatal(r)
	}
}

func TestReportBudgetAndConsoleDiagnostics(t *testing.T) {
	path := filepath.Join(t.TempDir(), "large")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate((10 << 20) + 1); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if data, err := ReadReport(path); err == nil || data != nil {
		t.Fatal("oversized report accepted")
	}
	summary := ReportSummary(Result{Text: "error: missing file"}, []byte("progress\nerror: missing file\nfatal: other problem\n"))
	if summary != "error: missing file\nfatal: other problem" {
		t.Fatal(summary)
	}
}
