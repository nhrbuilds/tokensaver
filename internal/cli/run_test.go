package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"tokensaver/internal/analytics"
)

// buildBinary compiles the real executable once per test run. Tests that
// exercise exit codes and signals must go through it, because only main
// turns an ExitError into a process status.
var repoRoot = func() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}()

// pristineEnv is the process environment before any test changed HOME with
// t.Setenv. Building must not inherit a test home, or go would create a fresh
// module and build cache inside the temporary directory.
var pristineEnv = os.Environ()

// All CLI tests share one binary. A single test's cleanup could remove it
// before later tests run, so remove its directory when the suite finishes.
var binaryDir string

func TestMain(m *testing.M) {
	// Binaries started by these tests inherit the environment. Point every
	// per-user location at a private directory so a test run never adds
	// analytics, cache, registry or backup files to the developer's home.
	home, err := os.MkdirTemp("", "tokensaver-cli-home-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, "create test home:", err)
		os.Exit(1)
	}
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home,
		"XDG_CONFIG_HOME":      filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":       filepath.Join(home, ".cache"),
		"XDG_DATA_HOME":        filepath.Join(home, ".local", "share"),
		"APPDATA":              filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":         filepath.Join(home, "AppData", "Local"),
		"CODEX_HOME":           filepath.Join(home, ".codex"),
		"TOKENSAVER_ANALYTICS": "on",
	} {
		os.Setenv(key, value)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "cleanup CLI test home:", err)
	}
	if binaryDir != "" {
		if err := os.RemoveAll(binaryDir); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup CLI test binary:", err)
			if code == 0 {
				code = 1
			}
		}
	}
	os.Exit(code)
}

var buildBinary = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "tokensaver-binary-*")
	if err != nil {
		return "", err
	}
	binaryDir = dir
	path := filepath.Join(dir, "tokensaver")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", path, "./cmd/tokensaver")
	cmd.Dir = repoRoot
	cmd.Env = pristineEnv
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", errors.New(string(out))
	}
	return path, nil
})

func runBinary(t *testing.T, argv ...string) (string, int) {
	t.Helper()
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, argv...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return out.String(), code
}

func needSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell-backed run cases skip on Windows")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("no sh: %v", err)
	}
}

func TestRunBinaryNotFoundExits127(t *testing.T) {
	needSh(t)
	_, code := runBinary(t, "run", "tokensaver-no-such-command-xyz")
	if code != 127 {
		t.Fatalf("exit %d, want 127", code)
	}
}

func TestRunBinaryNotExecutableExits126(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not stop execution on Windows")
	}
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, code := runBinary(t, "run", path)
	if code != 126 {
		t.Fatalf("exit %d, want 126", code)
	}
}

func TestRunBinarySignalExits128PlusSignal(t *testing.T) {
	needSh(t)
	_, code := runBinary(t, "run", "sh", "-c", "kill -TERM $$")
	if code != 143 {
		t.Fatalf("exit %d, want 143", code)
	}
}

func TestRunBinaryPassesExitCodeThrough(t *testing.T) {
	needSh(t)
	out, code := runBinary(t, "run", "sh", "-c", "echo hello; exit 7")
	if code != 7 || out != "hello\n" {
		t.Fatalf("exit %d out %q", code, out)
	}
}

// The generic path is lossless: a large listing reaches the agent whole, so
// there is no recall hint and no stored entry. The recall store and its
// selection flags are covered directly in recall_test.go.
func TestRunBinaryGenericIsLossless(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 400; i++ {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("noise-padding-line-%03d", i)), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	t.Chdir(root)
	listing := []string{"run", "ls"}
	if runtime.GOOS == "windows" {
		listing = []string{"run", "cmd.exe", "/d", "/c", "dir", "/b"}
	}
	out, code := runBinary(t, listing...)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(out, "tokensaver recall ") {
		t.Fatalf("lossless output must not carry a recall hint: %q", out[:min(120, len(out))])
	}
	for _, name := range []string{"noise-padding-line-000", "noise-padding-line-399"} {
		if !strings.Contains(out, name) {
			t.Fatalf("lossless listing dropped %s", name)
		}
	}
	listed, _ := runBinary(t, "recall", "--list")
	if !strings.Contains(listed, "no stored output") {
		t.Fatalf("nothing should have been stored: %q", listed)
	}
}

func TestHookAttributionRecordsOnlyExecutedCommands(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	t.Setenv("TOKENSAVER_HOOK", "on")
	t.Setenv("TOKENSAVER_HOOK_EXCLUDE", "")
	t.Setenv("CODEX_HOME", t.TempDir())
	out, code := runBinary(t, "rewrite", "--hook-agent=opencode", "--", "git status && git diff")
	if code != 0 || strings.Count(out, "run --hook-agent=opencode -- git ") != 2 {
		t.Fatalf("rewrite exit %d: %q", code, out)
	}
	if _, code := runBinary(t, "run", "--hook-agent=private", "--", "go", "version"); code == 0 {
		t.Fatal("accepted unknown agent")
	}
	version := []string{"go", "version"}
	if runtime.GOOS == "windows" {
		version = []string{"cmd.exe", "/d", "/c", "ver"}
	}
	for _, args := range [][]string{
		append([]string{"run", "--hook-agent=claude", "--"}, version...),
		append([]string{"run"}, version...),
	} {
		if out, code := runBinary(t, args...); code != 0 {
			t.Fatalf("exit %d: %q", code, out)
		}
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	var events []analytics.Event
	skipped, err := analytics.ReadDays(dir, func(time.Time) func(analytics.Event) {
		return func(e analytics.Event) { events = append(events, e) }
	})
	if err != nil || skipped != 0 || len(events) != 2 ||
		events[0].Source != "hook" || events[0].Agent != "Claude Code" ||
		events[1].Source != "cli" || events[1].Agent != "" {
		t.Fatalf("events %+v, skipped %d, error %v", events, skipped, err)
	}
}

// The analytics event for run carries sizes only, never the command text.
func TestRunBinaryAnalyticsWithoutCommandText(t *testing.T) {
	needSh(t)
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	t.Chdir(root)
	marker := "uniquessecretmarker12345"
	_, code := runBinary(t, "run", "sh", "-c", "echo "+marker)
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(paths) != 1 {
		t.Fatalf("analytics files %v (%v)", paths, err)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Count(text, "\n") != 1 || !strings.Contains(text, `"t":"run"`) {
		t.Fatalf("expected exactly one run event, got %q", text)
	}
	if strings.Contains(text, marker) || strings.Contains(text, `"sh"`) || strings.Contains(text, "echo") {
		t.Fatalf("analytics leaked command text: %q", text)
	}
}

func canonicalDir(t *testing.T, dir string) string {
	t.Helper()
	path, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return path
}
