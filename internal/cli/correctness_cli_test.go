package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func correctnessBinary(t *testing.T, stdin string, argv ...string) (string, int) {
	t.Helper()
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, argv...)
	cmd.Stdin = strings.NewReader(stdin)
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

func TestCorrectnessCLIReadStatusAndErrors(t *testing.T) {
	tempHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	root := t.TempDir()
	files := map[string][]byte{
		"ok.txt":   []byte("alpha\r\nβeta\r\n"),
		"many.txt": []byte(strings.Repeat("row\n", 100)),
		"bad.txt":  []byte("ok\xffbad\n"),
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(root, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}

	out, code := correctnessBinary(t, "", "read", "--quiet", "--root", root, filepath.Join(root, "ok.txt"))
	if code != 0 || out != "alpha\r\nβeta\r\n" {
		t.Fatalf("successful read: exit %d out %q", code, out)
	}

	out, code = correctnessBinary(t, "", "read", "--quiet", "--root", root, filepath.Join(root, "missing.txt"))
	if code == 0 {
		t.Fatalf("missing read exited 0: %q", out)
	}
	if !strings.Contains(out, "read failed") || !strings.Contains(out, "missing.txt") {
		t.Errorf("missing read error text: %q", out)
	}

	out, code = correctnessBinary(t, "", "read", "--quiet", "--max-lines", "5", "--root", root, filepath.Join(root, "many.txt"))
	if code == 0 {
		t.Fatalf("over-budget read exited 0: %q", out)
	}
	for _, want := range []string{"read failed", "over budget: retry with match", "start_line and end_line"} {
		if !strings.Contains(out, want) {
			t.Errorf("over-budget read error missing %q: %q", want, out)
		}
	}

	out, code = correctnessBinary(t, "", "read", "--quiet", "--root", root, filepath.Join(root, "bad.txt"))
	if code == 0 {
		t.Fatalf("invalid UTF-8 read exited 0: %q", out)
	}
	if strings.Contains(out, "\uFFFD") || !strings.Contains(strings.ToLower(out), "utf-8") {
		t.Errorf("invalid UTF-8 read did not refuse losslessly: %q", out)
	}
}

func TestCorrectnessCLIFilterStatusAndDisclosure(t *testing.T) {
	tempHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")

	in := "line one\r\nline two\n"
	out, code := correctnessBinary(t, in, "filter", "--quiet")
	if code != 0 || out != in {
		t.Fatalf("lossless filter: exit %d out %q", code, out)
	}

	out, code = correctnessBinary(t, "1\n2\n3\n4\n5\n", "filter", "--quiet", "--max-lines", "2")
	if code == 0 {
		t.Fatalf("over-budget filter exited 0: %q", out)
	}
	for _, want := range []string{"input exceeds the output budget", "--adaptive", "--max-chars"} {
		if !strings.Contains(out, want) {
			t.Errorf("over-budget filter error missing %q: %q", want, out)
		}
	}

	logInput := strings.Repeat("INFO ok\n", 50) + "ERROR boom\n"
	out, code = correctnessBinary(t, logInput, "filter", "--quiet", "--diagnostics", "--max-lines", "5")
	if code != 0 {
		t.Fatalf("diagnostic filter failed: exit %d out %q", code, out)
	}
	if !strings.Contains(out, "diagnostic excerpts:") || !strings.Contains(out, "of 51 lines") || !strings.Contains(out, "ERROR boom") {
		t.Errorf("diagnostic filter did not disclose its sample: %q", out)
	}
}

func TestCorrectnessCLIRunInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal forwarding test uses POSIX signals")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	tempHome(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	dir := t.TempDir()
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	// A shell waiting for an external touch can discard an interrupt when
	// touch exits successfully. Publish readiness with a shell builtin.
	cmd := exec.Command(bin, "run", "sh", "-c", "echo started; : > marker; sleep 30")
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(dir, "marker")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatal("child did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-done:
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("tokensaver run did not stop after interrupt")
	}
	var ee *exec.ExitError
	if !errors.As(waitErr, &ee) || ee.ExitCode() != 130 {
		t.Fatalf("interrupted run: err=%v exit=%v out=%q", waitErr, ee, out.String())
	}
	if !strings.Contains(out.String(), "started") {
		t.Errorf("interrupted run lost output before the signal: %q", out.String())
	}
}
