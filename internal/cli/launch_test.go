package cli

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func setupLaunchTest(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture executes POSIX scripts and uses Unix signals")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(upstream.Close)
	config := fmt.Sprintf("bind = \"127.0.0.1:0\"\nmax_request_bytes = 1024\n\n[upstreams.test]\nprovider = \"anthropic\"\nbase_url = %q\nallowed_paths = [\"/v1/messages\"]\nmethods = [\"POST\"]\n", upstream.URL)
	path := filepath.Join(t.TempDir(), "proxy.toml")
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = runBinary(t, "proxy", "stop") })
	return path
}

func TestLaunchAgentEnvironmentAndExitCode(t *testing.T) {
	configPath := setupLaunchTest(t)
	binDir := t.TempDir()
	capture := filepath.Join(t.TempDir(), "capture")
	script := "#!/bin/sh\nprintf '%s\\n%s\\n' \"$ANTHROPIC_BASE_URL\" \"${TOKENSAVER_PROXY_ADMIN_TOKEN-unset}\" > \"$LAUNCH_CAPTURE\"\nprintf 'agent output\\n'\nexit 7\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LAUNCH_CAPTURE", capture)
	t.Setenv(proxyTokenEnv, "parent-secret")
	output, code := runBinary(t, "launch", "--agent", "claude", "--config", configPath)
	if code != 7 || output != "agent output\n" {
		t.Fatalf("exit %d output %q", code, output)
	}
	data, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "http://127.0.0.1:") || lines[1] != "unset" {
		t.Fatalf("captured environment: %q", data)
	}
}

func TestSplitLaunchArgs(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		flags []string
		rest  []string
	}{
		{"agent then flags", []string{"--agent", "claude", "--config", "/x"}, []string{"--agent", "claude", "--config", "/x"}, nil},
		{"agent flag-looking args", []string{"--agent", "claude", "-p", "hi"}, []string{"--agent", "claude"}, []string{"-p", "hi"}},
		{"equals form", []string{"--agent=claude", "--verbose"}, []string{"--agent=claude"}, []string{"--verbose"}},
		{"terminator", []string{"--env", "VAR", "--", "cmd", "--x"}, []string{"--env", "VAR"}, []string{"cmd", "--x"}},
		{"command first", []string{"cmd", "--config", "x"}, nil, []string{"cmd", "--config", "x"}},
		{"help", []string{"-h"}, []string{"-h"}, nil},
		{"route flags", []string{"--route-model", "m", "--route-upstream=cheap"}, []string{"--route-model", "m", "--route-upstream=cheap"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flags, rest := splitLaunchArgs(tt.args)
			if !sameArgs(flags, tt.flags) || !sameArgs(rest, tt.rest) {
				t.Fatalf("got %v | %v, want %v | %v", flags, rest, tt.flags, tt.rest)
			}
		})
	}
}

func sameArgs(got, want []string) bool {
	if len(got) == 0 && len(want) == 0 {
		return true
	}
	return reflect.DeepEqual(got, want)
}

func TestLaunchAgentArgsWithoutSeparator(t *testing.T) {
	configPath := setupLaunchTest(t)
	binDir := t.TempDir()
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	output, code := runBinary(t, "launch", "--agent", "claude", "--config", configPath, "-p", "hi")
	if code != 0 {
		t.Fatalf("exit %d, output %q", code, output)
	}
	if output != "-p\nhi\n" {
		t.Fatalf("agent arguments %q, want %q", output, "-p\nhi\n")
	}
}

func TestLaunchGenericCommandSignalExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal exit codes skip on Windows")
	}
	needSh(t)
	configPath := setupLaunchTest(t)
	_, code := runBinary(t, "launch", "--env", "TEST_BASE_URL", "--config", configPath, "--", "sh", "-c", "kill -TERM $$")
	if code != 143 {
		t.Fatalf("exit %d, want 143", code)
	}
}

func TestLaunchForwardsTermination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX signal forwarding skips on Windows")
	}
	needSh(t)
	configPath := setupLaunchTest(t)
	binDir := t.TempDir()
	ready := filepath.Join(t.TempDir(), "ready")
	script := "#!/bin/sh\ntrap 'exit 42' TERM\n: > \"$LAUNCH_READY\"\nwhile :; do sleep 1; done\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LAUNCH_READY", ready)
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "launch", "--agent", "claude", "--config", configPath)
	cmd.Env = os.Environ()
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatal("agent did not become ready")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 42 {
			t.Fatalf("wait error %v, want exit 42", err)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal("launcher did not exit after SIGTERM")
	}
}

func TestLaunchRouteFlagsUseDedicatedSession(t *testing.T) {
	configPath := setupLaunchTest(t)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()
	routesPath := filepath.Join(t.TempDir(), "routes.toml")
	routes := fmt.Sprintf("[route_targets.cheap]\nprovider = \"anthropic\"\nbase_url = %q\nmodel = \"cheap-model\"\n", target.URL)
	if err := os.WriteFile(routesPath, []byte(routes), 0600); err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	capture := filepath.Join(t.TempDir(), "route-url")
	script := "#!/bin/sh\nprintf '%s' \"$ANTHROPIC_BASE_URL\" > \"$LAUNCH_ROUTE_CAPTURE\"\nexit 7\n"
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("LAUNCH_ROUTE_CAPTURE", capture)
	_, code := runBinary(t, "launch", "--agent", "claude", "--config", configPath, "--routes-config", routesPath, "--route-upstream", "cheap")
	if code != 7 {
		t.Fatalf("exit %d, want 7", code)
	}
	data, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	bind := strings.TrimPrefix(string(data), "http://")
	if bind == string(data) || !strings.HasPrefix(bind, "127.0.0.1:") {
		t.Fatalf("unexpected routed base URL %q", data)
	}
	conn, err := net.DialTimeout("tcp", bind, 200*time.Millisecond)
	if err == nil {
		conn.Close()
		t.Fatal("routed session proxy is still running after agent exit")
	}
}
