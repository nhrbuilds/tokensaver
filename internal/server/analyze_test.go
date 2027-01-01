package server

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

// The MCP shell op must use the same analyzer the run command does, so a
// failing go test reaches the agent as a failure summary with the failing test
// intact, not as the full verbose log.
func TestShellOpUsesGoTestAnalyzer(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain: %v", err)
	}
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.21\n"), 0600)
	os.WriteFile(filepath.Join(dir, "m_test.go"), []byte(
		"package m\n\nimport \"testing\"\n\n"+
			"func TestFiller(t *testing.T){ for i:=0;i<150;i++{ t.Run(\"c\", func(t *testing.T){}) } }\n"+
			"func TestBuriedFailure(t *testing.T){ t.Fatalf(\"receipt total: got 6119 want 4229\") }\n"), 0600)
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "go", "args": []string{"test", "-v", "./..."}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	if !strings.Contains(got, "TestBuriedFailure") || !strings.Contains(got, "got 6119 want 4229") {
		t.Fatalf("the analyzer summary dropped the failure:\n%s", got)
	}
	if !strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("a cut summary must offer recall:\n%s", got)
	}
	if strings.Contains(got, "=== RUN") {
		t.Fatalf("verbose frames should be collapsed:\n%s", got)
	}
}

// The MCP shell op must drive the report-file analyzers too: a vitest-shaped
// command is rewritten to write JSON to a file, and the summary comes from
// that file rather than the console output it cannot trust.
func TestShellOpUsesReportFileAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	var shim strings.Builder
	shim.WriteString("#!/bin/sh\n")
	shim.WriteString("for a in \"$@\"; do\n  case \"$a\" in --outputFile=*) out=\"${a#--outputFile=}\";; esac\ndone\n")
	shim.WriteString("for i in $(seq 1 80); do printf 'progress %s\\n' \"$i\"; done\n")
	shim.WriteString("cat > \"$out\" <<'JSON'\n")
	shim.WriteString(`{"numPassedTests":0,"numFailedTests":1,"numPendingTests":0,"numTotalTests":1,"testResults":[{"name":"` + dir + `/calc.test.js","status":"failed","message":"","assertionResults":[{"status":"failed","fullName":"total","title":"total","failureMessages":["AssertionError: expected 450 to be 400\n    at ` + dir + `/calc.test.js:207:33"]}]}]}`)
	shim.WriteString("\nJSON\nexit 1\n")
	os.WriteFile(filepath.Join(dir, "vitest"), []byte(shim.String()), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "vitest", "args": []string{"run"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{"total", "expected 450 to be 400", "calc.test.js:207:33"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("report-file summary dropped %q:\n%s", needle, got)
		}
	}
	if strings.Contains(got, "progress ") {
		t.Fatalf("console progress leaked into the summary:\n%s", got)
	}
}

// The MCP shell op must use the linter analyzers: every eslint problem
// survives with its position, and repeats fold into one line.
func TestShellOpUsesLinterAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	// A shim that prints an eslint stylish report. The messages share one rule
	// and one text, the common case in a large run.
	var b strings.Builder
	b.WriteString("#!/bin/sh\ncat <<'REPORT'\n\n/w/big.js\n")
	for i := 0; i < 70; i++ {
		fmt.Fprintf(&b, "  %d:5  error  value assigned but never used  no-unused-vars\n", i+1)
	}
	b.WriteString("\n✖ 70 problems (70 errors, 0 warnings)\nREPORT\nexit 1\n")
	os.WriteFile(filepath.Join(dir, "eslint"), []byte(b.String()), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"big.js"}})
	if !isErr {
		t.Fatalf("a failed command was reported as success: %s", got)
	}
	for _, needle := range []string{"/w/big.js", "1:5,2:5,3:5", ",70:5  error", "no-unused-vars", "✖ 70 problems"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("eslint summary dropped %q:\n%s", needle, got)
		}
	}
}

// An injected report format never reaches the MCP caller, even when the
// summary cannot be recalled, and a failed run keeps its exit status.
func TestShellOpNeverReturnsInjectedMachineFormat(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	// Two folded issues, so the summary could be longer than the report only
	// if the server fell back to it; no recall store is configured.
	issue := func(row int) string {
		return fmt.Sprintf(`{"code":"F401","filename":"a.py","location":{"column":8,"row":%d},"message":"unused import"}`, row)
	}
	script := "#!/bin/sh\ncat <<'JSON'\n[" + issue(3) + "," + issue(5) + "," + issue(9) + "]\nJSON\necho 'warning: b.py skipped' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ruff"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
	}
	got, _ := callShellTool(t, c, map[string]any{"command": "ruff", "args": []string{"check"}})
	for _, needle := range []string{"a.py:3:8", "a.py:5:8", "a.py:9:8", "warning: b.py skipped", "tokensaver: exit 1"} {
		if !strings.Contains(got, needle) {
			t.Fatalf("%q missing:\n%s", needle, got)
		}
	}
	if strings.Contains(got, `"code":`) || strings.Contains(got, "tokensaver recall") {
		t.Fatalf("machine format or dangling recall hint:\n%s", got)
	}
}
