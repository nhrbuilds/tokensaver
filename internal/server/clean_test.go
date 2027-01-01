package server

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// countedTool puts a fake tool on PATH that records each invocation, prints
// output and exits code. It returns the server and the invocation counter.
func countedTool(t *testing.T, name, output string, code int) (Config, func() int) {
	requireShellScript(t)
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	calls := filepath.Join(home, "calls")
	script := "#!/bin/sh\necho x >> '" + calls + "'\ncat <<'OUT'\n" + output + "\nOUT\nexit " + strconv.Itoa(code) + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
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
	return c, func() int {
		b, _ := os.ReadFile(calls)
		return strings.Count(string(b), "x")
	}
}

func TestShellOpCleanReport(t *testing.T) {
	for _, code := range []int{0, 2} {
		c, _ := countedTool(t, "ruff", "[]\nwarning: b.py skipped", code)
		got, _ := callShellTool(t, c, map[string]any{"command": "ruff", "args": []string{"check"}})
		want := "ruff: no problems\nwarning: b.py skipped"
		if code != 0 {
			want = "[]\nwarning: b.py skipped\ntokensaver: exit 2"
		}
		if got != want {
			t.Fatalf("exit %d: got %q want %q", code, got, want)
		}
	}
}

// Output the reducer cannot parse comes from the single run of the command.
func TestShellOpUnparsedOutputRunsOnce(t *testing.T) {
	for _, code := range []int{0, 2} {
		c, calls := countedTool(t, "ruff", "error: unknown flag --output-format", code)
		got, isError := callShellTool(t, c, map[string]any{"command": "ruff", "args": []string{"check"}})
		if n := calls(); n != 1 {
			t.Fatalf("exit %d: command ran %d times", code, n)
		}
		if !strings.Contains(got, "error: unknown flag --output-format") {
			t.Fatalf("exit %d: output lost: %q", code, got)
		}
		if isError != (code != 0) || (code != 0 && !strings.Contains(got, "exit status 2")) {
			t.Fatalf("exit %d: status lost: isError=%t %q", code, isError, got)
		}
	}
}
