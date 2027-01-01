package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

func TestFilteredShellReportsFailure(t *testing.T) {
	c, dir := filterShellConfig(t)
	script := "for i in $(seq 1 100); do echo \"record $i\"; done\necho 'error: record 77 is corrupt'\nexit 3\n"
	if err := os.WriteFile(filepath.Join(dir, "fail.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "bash", "args": []string{"fail.sh"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success:\n%s", got)
	}
	for _, needle := range []string{"exit status 3", "record 1\n", "record 100", "error: record 77 is corrupt"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("failed output dropped %q:\n%s", needle, got)
		}
	}
}

// An analyzer's reduced view of a failed command is still a failure.
func TestShellOpAnalyzedFailureIsError(t *testing.T) {
	c := shimConfig(t, "eslint", "printf '\\n/w/a.js\\n  1:5  error  unused  no-unused-vars\\n\\n✖ 1 problem (1 error, 0 warnings)\\n'\nexit 1\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"a.js"}})
	if !isErr || !strings.Contains(got, "no-unused-vars") {
		t.Fatalf("isError=%t:\n%s", isErr, got)
	}
}

func TestShellOpAnalyzedTimeoutKeepsOutput(t *testing.T) {
	c := shimConfig(t, "eslint", "printf '\\n/w/a.js\\n  1:5  error  unused  no-unused-vars\\n\\n✖ 1 problem (1 error, 0 warnings)\\n'\nexec sleep 5\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"a.js"}, "timeout": 1})
	if !isErr || !strings.Contains(got, "no-unused-vars") {
		t.Fatalf("isError=%t:\n%q", isErr, got)
	}
}

// A clipped failure names a recall entry that holds everything.
func TestShellOpLongFailureHasRecallHint(t *testing.T) {
	c := shimConfig(t, "noisy", "for i in $(seq 1 500); do echo \"line $i\"; done\nexit 3\n")
	c.Limits = condense.Limits{Chars: 2000, Lines: 50}
	got, isErr := callShellTool(t, c, map[string]any{"command": "noisy"})
	if !isErr || !strings.Contains(got, "exit status 3") || strings.Contains(got, "line 500") {
		t.Fatalf("isError=%t:\n%s", isErr, got)
	}
	if raw := recalled(t, c.Recall, got); !strings.Contains(raw, "line 500\n") {
		t.Fatalf("recall entry incomplete:\n%s", raw)
	}
}

func TestShellOpLongFailureWithoutRecallIsComplete(t *testing.T) {
	for name, store := range brokenRecall(t) {
		t.Run(name, func(t *testing.T) {
			c := shimConfig(t, "noisy", "for i in $(seq 1 500); do echo \"line $i\"; done\nexit 3\n")
			c.Limits, c.Recall = condense.Limits{Chars: 2000, Lines: 50}, store
			got, isErr := callShellTool(t, c, map[string]any{"command": "noisy"})
			if !isErr || !strings.Contains(got, "exit status 3") || !strings.Contains(got, "line 500\n") {
				t.Fatalf("isError=%t:\n%s", isErr, got)
			}
		})
	}
}

func TestShellOpReportRecallHoldsReport(t *testing.T) {
	c := shimConfig(t, "vitest", "for a in \"$@\"; do case \"$a\" in --outputFile=*) out=\"${a#--outputFile=}\";; esac; done\n"+
		"echo 'console warning'\n"+
		"cat >\"$out\" <<'J'\n"+
		`{"numPassedTests":1,"numFailedTests":1,"numTotalTests":2,"testResults":[{"name":"/w/calc.test.js","status":"failed","assertionResults":[{"status":"failed","fullName":"total","failureMessages":["expected 450 to be 400"]}]}]}`+
		"\nJ\nexit 1\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "vitest", "args": []string{"run"}})
	if !isErr || !strings.Contains(got, "expected 450 to be 400") {
		t.Fatalf("isError=%t:\n%s", isErr, got)
	}
	raw := recalled(t, c.Recall, got)
	for _, want := range []string{`"numFailedTests":1`, "console warning"} {
		if !strings.Contains(raw, want) {
			t.Fatalf("recall entry lacks %q:\n%s", want, raw)
		}
	}
}

func recalled(t *testing.T, store recall.Store, got string) string {
	t.Helper()
	_, rest, ok := strings.Cut(got, "tokensaver recall ")
	if !ok {
		t.Fatalf("no recall hint:\n%s", got)
	}
	_, raw, err := store.Load(strings.Fields(rest)[0])
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
