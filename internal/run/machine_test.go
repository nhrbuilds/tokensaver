package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/recall"
)

// Requirement 2.3: without a recall store the findings are still printed
// unfolded, and a failed run never reads as clean.
func TestInjectedPlanFallbacks(t *testing.T) {
	needShell(t)
	issue := `{"code":"F401","filename":"a.py","location":{"column":8,"row":ROW},"message":"unused import"}`
	report := "[" + strings.Replace(issue, "ROW", "3", 1) + "," + strings.Replace(issue, "ROW", "9", 1) + "]"
	for _, c := range []struct {
		name, tool, flag, machine string
		argv, want                []string
		noStore                   bool
	}{
		{name: "store failure", tool: "ruff", flag: "--output-format=json", machine: report,
			argv: []string{"ruff", "check"}, want: []string{"a.py:3:8", "a.py:9:8", "tokensaver: exit 1"}, noStore: true},
		{name: "empty report on a failed run", tool: "ruff", flag: "--output-format=json", machine: "[]",
			argv: []string{"ruff", "check"}, want: []string{"tokensaver: exit 1"}},
		{name: "jest fails outside the tests", tool: "jest", flag: "--json",
			machine: `{"numPassedTests":1,"numTotalTests":1,"testResults":[{"name":"a.test.js","status":"passed"}]}` + "\ncoverage threshold not met",
			argv:    []string{"jest"}, want: []string{"1 passed, 0 failed", "coverage threshold not met", "tokensaver: exit 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fakeTool(t, c.tool, c.flag, c.machine, "plain")
			o, out, _ := testOptions(t)
			if c.noStore {
				o.Store = recall.Store{}
			}
			if _, err := Command(context.Background(), c.argv, o); err != nil {
				t.Fatal(err)
			}
			for _, w := range c.want {
				if !strings.Contains(out.String(), w) {
					t.Fatalf("%q missing:\n%s", w, out.String())
				}
			}
			if strings.Contains(out.String(), `"code":`) || strings.Contains(out.String(), `"testResults"`) ||
				(c.noStore && strings.Contains(out.String(), "tokensaver recall")) {
				t.Fatalf("machine format or dangling hint:\n%s", out.String())
			}
		})
	}
}

// Requirement 2.3: a go test -v run under rawThreshold prints its
// reconstruction, not the event stream.
func TestSmallGoTestPrintsNoEvents(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' '{\"Action\":\"output\",\"Package\":\"p\",\"Output\":\"ok  \\tp\\n\"}'\n"
	if err := os.WriteFile(filepath.Join(dir, "go"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	o, out, _ := testOptions(t)
	if _, err := Command(context.Background(), []string{"go", "test", "-v"}, o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), `"Action"`) {
		t.Fatalf("event stream printed:\n%s", out.String())
	}
}
