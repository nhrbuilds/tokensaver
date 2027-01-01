package run

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

// testFilterBody matches the sh wrapper so the named-filter path can be
// exercised with a real registry; the generic path is covered through ls.
const testFilterBody = `[filters.testx]
description = "test filter"
match_command = "^sh\\b"
max_lines = 5
`

func testOptions(t *testing.T) (Options, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_RUN", "")
	t.Setenv("TOKENSAVER_VERBOSE", "")
	t.Setenv("TOKENSAVER_ANALYZE", "")
	userFile := filepath.Join(home, "filters.toml")
	if err := os.WriteFile(userFile, []byte(testFilterBody), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	return Options{
		Stdout:   &out,
		Stderr:   &errBuf,
		Registry: filters.New(filters.Options{UserFile: userFile}),
		Store:    recall.Store{Dir: filepath.Join(home, "recall")},
	}, &out, &errBuf
}

const shell = "sh"

func needShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell cases do not run on Windows")
	}
	if _, err := exec.LookPath(shell); err != nil {
		t.Skipf("no %s: %v", shell, err)
	}
}

func TestRunExitCodes(t *testing.T) {
	needShell(t)
	for _, c := range []struct {
		script string
		want   int
	}{
		{"exit 0", 0},
		{"exit 1", 1},
		{"exit 7", 7},
	} {
		o, _, _ := testOptions(t)
		s, err := Command(context.Background(), []string{shell, "-c", c.script}, o)
		if err != nil {
			t.Fatal(err)
		}
		if s.Exit != c.want || s.Failed != (c.want != 0) {
			t.Errorf("%q: exit %d failed %t, want %d", c.script, s.Exit, s.Failed, c.want)
		}
		if !s.Comparable || s.Original != s.Returned {
			t.Errorf("%q: passthrough must record both sizes: %+v", c.script, s)
		}
	}
}

func TestRunCommandNotFound(t *testing.T) {
	o, _, errBuf := testOptions(t)
	s, err := Command(context.Background(), []string{"tokensaver-no-such-command-xyz"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 127 || !s.Failed || s.Comparable {
		t.Fatalf("exit %d comparable %t, want 127 and false", s.Exit, s.Comparable)
	}
	if !strings.Contains(errBuf.String(), "command not found") {
		t.Fatalf("stderr %q", errBuf.String())
	}
}

func TestRunNotExecutable(t *testing.T) {
	needShell(t)
	if runtime.GOOS == "windows" {
		t.Skip("permission bits do not stop execution on Windows")
	}
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0644); err != nil {
		t.Fatal(err)
	}
	o, _, errBuf := testOptions(t)
	s, err := Command(context.Background(), []string{path}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 126 {
		t.Fatalf("exit %d, want 126 (stderr %q)", s.Exit, errBuf.String())
	}
}

func TestRunSignalBecomes128PlusSignal(t *testing.T) {
	needShell(t)
	o, _, _ := testOptions(t)
	// The shell terminates itself with SIGTERM, exactly as a forwarded
	// signal would.
	s, err := Command(context.Background(), []string{shell, "-c", "kill -TERM $$"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if want := 128 + int(syscall.SIGTERM); s.Exit != want {
		t.Fatalf("exit %d, want %d", s.Exit, want)
	}
}

func TestRunStdoutStderrOrder(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{shell, "-c", "echo a; echo b >&2; echo c; echo d >&2; echo e"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "a\nb\nc\nd\ne\n" {
		t.Fatalf("order broken: %q", got)
	}
	if s.Exit != 0 {
		t.Fatalf("exit %d", s.Exit)
	}
}

func TestRunSmallOutputPassesThroughUnchanged(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	raw := strings.Repeat("x", 100)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw {
		t.Fatal("small output changed")
	}
	// The threshold wins even when a filter matches the command.
	if s.Stored || s.Filter != "" || s.ID != "" {
		t.Fatalf("small output must not be stored: %+v", s)
	}
}

func TestRunCondensesAndStores(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	long := "keep1\n" + strings.Repeat("noise padding line here\n", 2000) + "keep2\n"
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + long + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "testx" || !s.Stored || s.ID == "" {
		t.Fatalf("expected the matching filter and a stored entry: %+v", s)
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
	body := out.String()
	if !strings.HasPrefix(body, "keep1") || !strings.HasSuffix(body, "… 1997 more lines: tokensaver recall "+s.ID+"\n") {
		t.Fatalf("unexpected output %q", body[:min(120, len(body))])
	}
	// The recall store reproduces the raw output byte for byte.
	_, raw, err := o.Store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != long {
		t.Fatalf("recall differs: %d vs %d bytes", len(raw), len(long))
	}
}

// The generic path is lossless: a large listing must reach the agent whole,
// with no cut, no recall hint and no silent line loss.
func TestRunGenericPathIsLossless(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	for i := 0; i < 400; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("noise-padding-line-%03d", i)), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"ls"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Stored || s.ID != "" {
		t.Fatalf("a lossless run must not offer a recall hint: %+v", s)
	}
	if s.Returned != s.Original {
		t.Fatalf("lossless output must keep every byte: %+v", s)
	}
	body := out.String()
	for _, name := range []string{"noise-padding-line-000", "noise-padding-line-399"} {
		if !strings.Contains(body, name) {
			t.Fatalf("lossless listing dropped %s", name)
		}
	}
}

// A generic command whose raw output genuinely shrinks is only ever that small
// because ANSI was stripped; the cut is never content, so no hint appears and
// nothing is stored.
func TestRunGenericStripANSIIsNotACut(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	o.Limits.Strip = true
	// A grep is a verbose family, so it takes the generic path. Its output is
	// long enough that stripping ANSI shrinks it, but no line is a cut.
	dir := t.TempDir()
	var b strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "\x1b[32mline-%03d-%s\x1b[0m\n", i, strings.Repeat("x", 40))
	}
	if err := os.WriteFile(filepath.Join(dir, "ansi.txt"), []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	s, err := Command(context.Background(), []string{"grep", "line-", "ansi.txt"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Stored || s.ID != "" {
		t.Fatalf("ANSI stripping is not a content cut: %+v", s)
	}
	if strings.Contains(out.String(), "\x1b[") {
		t.Fatal("ANSI escapes survived")
	}
	for _, want := range []string{"line-000", "line-199"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("a line was dropped: %s missing", want)
		}
	}
}

func TestRunNeverWorse(t *testing.T) {
	needShell(t)
	restore := applyEntry
	defer func() { applyEntry = restore }()
	o, out, _ := testOptions(t)
	// A filter that always expands must lose against the raw output.
	applyEntry = func(_ *filters.Entry, raw string, _ int) (string, error) { return raw + strings.Repeat("x", 100), nil }
	raw := strings.Repeat("raw ", 200) // 800 bytes, above the raw threshold
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw {
		t.Fatalf("raw output was replaced: %d bytes", out.Len())
	}
	if s.Filter != "testx" || s.Returned != s.Original {
		t.Fatalf("%+v", s)
	}
}

func TestRunNeverWorseWithMultibyteOutput(t *testing.T) {
	needShell(t)
	restore := applyEntry
	defer func() { applyEntry = restore }()
	o, out, _ := testOptions(t)
	// The condenser counts runes; the guard must compare bytes.
	applyEntry = func(*filters.Entry, string, int) (string, error) { return strings.Repeat("€€", 400), nil }
	raw := strings.Repeat("a", 900)
	_, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw {
		t.Fatalf("multibyte filter output replaced the raw text: %d bytes", out.Len())
	}
}

func TestRunRawFallbackOnFilterError(t *testing.T) {
	needShell(t)
	restore := applyEntry
	defer func() { applyEntry = restore }()
	o, out, _ := testOptions(t)
	applyEntry = func(*filters.Entry, string, int) (string, error) { return "", context.DeadlineExceeded }
	raw := strings.Repeat("out\n", 200)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw || s.Filter != "testx" || s.Returned != s.Original {
		t.Fatalf("filter error must fall back to raw: %+v", s)
	}
}

func TestRunRawFallbackOnFilterPanic(t *testing.T) {
	needShell(t)
	restore := applyEntry
	defer func() { applyEntry = restore }()
	o, out, _ := testOptions(t)
	applyEntry = func(*filters.Entry, string, int) (string, error) { panic("filter exploded") }
	raw := strings.Repeat("out\n", 200)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw {
		t.Fatalf("a panicking filter must fall back to raw: %d bytes", out.Len())
	}
	if s.Stored {
		t.Fatal("no hint was printed, so nothing should be stored")
	}
}

func TestRunOversizedOutputStreamsRaw(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{shell, "-c", "yes | head -c 11000000"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.Len() != 11000000 {
		t.Fatalf("streamed %d bytes", out.Len())
	}
	if s.Stored || s.ID != "" || s.Original != 11000000 || s.Returned != s.Original {
		t.Fatalf("%+v", s)
	}
}

func TestRunKillSwitch(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	t.Setenv("TOKENSAVER_RUN", "off")
	raw := strings.Repeat("line\n", 300)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != raw || s.Filter != "" {
		t.Fatalf("kill switch must pass through: %+v", s)
	}
}

func TestRunTerminalPassthrough(t *testing.T) {
	needShell(t)
	if runtime.GOOS == "windows" {
		t.Skip("character devices differ on Windows")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_RUN", "")
	devNull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer devNull.Close()
	o := Options{Stdout: devNull, Store: recall.Store{Dir: filepath.Join(home, "recall")}}
	raw := strings.Repeat("line\n", 300)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "" || s.Returned != s.Original || s.Stored {
		t.Fatalf("terminal output must not be filtered: %+v", s)
	}
}

func TestRunVerboseMetrics(t *testing.T) {
	needShell(t)
	o, out, errBuf := testOptions(t)
	t.Setenv("TOKENSAVER_VERBOSE", "1")
	raw := strings.Repeat("line\n", 300)
	s, err := Command(context.Background(), []string{shell, "-c", "printf %s '" + raw + "'"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 0 {
		t.Fatal(s)
	}
	if !strings.Contains(errBuf.String(), "tool=run") {
		t.Fatalf("metrics %q missing", errBuf.String())
	}
	if strings.Contains(errBuf.String(), "printf") || strings.Contains(out.String(), "tool=run") {
		t.Fatalf("metrics must stay on stderr and carry no command text: %q", errBuf.String())
	}
}

func TestRunContextCancellationKillsTheChild(t *testing.T) {
	needShell(t)
	o, _, _ := testOptions(t)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	s, err := Command(ctx, []string{shell, "-c", "sleep 30; echo done"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Failed || s.Exit == 0 {
		t.Fatalf("a cancelled child must fail: %+v", s)
	}
}

func TestRunLimitsFromEnvironment(t *testing.T) {
	t.Setenv("TOKENSAVER_MAX_CHARS", "50")
	t.Setenv("TOKENSAVER_MAX_LINES", "3")
	o, _, _ := testOptions(t)
	o.Limits = condense.Limits{Chars: 123, Lines: 45}
	if l := o.limits(); l.Chars != 50 || l.Lines != 3 {
		t.Fatalf("valid environment values must win: %+v", l)
	}
	t.Setenv("TOKENSAVER_MAX_CHARS", "not-a-number")
	t.Setenv("TOKENSAVER_MAX_LINES", "999999")
	if l := o.limits(); l.Chars != 123 || l.Lines != 45 {
		t.Fatalf("invalid environment values must be ignored: %+v", l)
	}
}

func TestRunEmptyCommand(t *testing.T) {
	o, _, _ := testOptions(t)
	if _, err := Command(context.Background(), nil, o); err == nil {
		t.Fatal("expected an error for an empty command")
	}
}

func TestStreamingDetection(t *testing.T) {
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{[]string{"tail", "-f", "log.txt"}, true},
		{[]string{"tail", "log.txt"}, false},
		{[]string{"docker", "logs", "-f", "web"}, true},
		{[]string{"kubectl", "logs", "--follow", "pod"}, true},
		{[]string{"watch", "ls"}, true},
		{[]string{"docker", "compose", "up"}, true},
		{[]string{"docker", "compose", "up", "-d"}, false},
		{[]string{"npm", "run", "dev"}, true},
		{[]string{"npm", "run", "build"}, false},
		{[]string{"yarn", "dev"}, true},
		{[]string{"git", "status"}, false},
		{[]string{"go", "test", "./..."}, false},
	} {
		if got := streaming(c.argv); got != c.want {
			t.Errorf("%v: streaming = %v, want %v", c.argv, got, c.want)
		}
	}
}

// A daemonized grandchild holds the pipe open after the command exits. The
// run must finish with the command, not with the pipe.
func TestRunGrandchildKeepsPipeOpen(t *testing.T) {
	needShell(t)
	o, out, _ := testOptions(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s, err := Command(context.Background(), []string{shell, "-c", "echo before; sleep 60 &"}, o)
		if err != nil {
			t.Error(err)
		}
		if s.Exit != 0 {
			t.Errorf("exit = %d", s.Exit)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("run blocked behind a grandchild that kept the pipe open")
	}
	if !strings.Contains(out.String(), "before") {
		t.Fatalf("output lost: %q", out.String())
	}
}

// A path with a slash that does not exist reports 127 like the shell does.
func TestRunMissingSlashPath(t *testing.T) {
	o, _, errBuf := testOptions(t)
	s, err := Command(context.Background(), []string{"./definitely-missing-xyz"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Exit != 127 {
		t.Fatalf("exit = %d, want 127", s.Exit)
	}
	if !strings.Contains(errBuf.String(), "No such file or directory") {
		t.Fatalf("message = %q", errBuf.String())
	}
}

// -f means follow only where the flag means follow.
func TestStreamingFlagMeaning(t *testing.T) {
	for _, c := range []struct {
		argv []string
		want bool
	}{
		{[]string{"docker", "compose", "-f", "f.yml", "ps"}, false},
		{[]string{"npm", "install", "-f"}, false},
		{[]string{"docker", "logs", "-f", "web"}, true},
		{[]string{"kubectl", "logs", "-f", "pod"}, true},
		{[]string{"tail", "-f", "log"}, true},
	} {
		if got := streaming(c.argv); got != c.want {
			t.Errorf("%v: streaming = %v, want %v", c.argv, got, c.want)
		}
	}
}
