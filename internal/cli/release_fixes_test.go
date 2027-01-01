package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/registry"
)

// Unknown commands and flags fail once, with the real command name, and
// exit 2 like other command-line tools.
func TestUsageErrorsExitTwoOnce(t *testing.T) {
	cases := []struct {
		argv []string
		want string
	}{
		{[]string{"nosuchcmd"}, `unknown command "nosuchcmd". Run tokensaver --help.`},
		{[]string{"cache"}, "cache needs stats or clear"},
		{[]string{"cache", "--bogus"}, "cache needs stats or clear"},
		{[]string{"version", "--json"}, `version takes no arguments, got "--json"`},
		{[]string{"--bogus"}, "flag provided but not defined: -bogus"},
		{[]string{"analytics", "--bogus"}, "flag provided but not defined: -bogus"},
		{[]string{"serve", "extra"}, `unexpected argument "extra" for tokensaver serve`},
	}
	for _, tc := range cases {
		out, code := runBinary(t, tc.argv...)
		if code != UsageExit {
			t.Errorf("%v: exit %d, want %d\n%s", tc.argv, code, UsageExit, out)
		}
		if n := strings.Count(out, tc.want); n != 1 {
			t.Errorf("%v: %q appears %d times in\n%s", tc.argv, tc.want, n, out)
		}
		if strings.Contains(out, "Usage: tokensaver "+tc.argv[0]+" [flags]") && tc.argv[0] != "--bogus" {
			t.Errorf("%v: printed usage under the wrong command:\n%s", tc.argv, out)
		}
	}
	if out, _ := runBinary(t, "--bogus"); !strings.Contains(out, "Usage: tokensaver serve [flags]") {
		t.Errorf("leading flag usage should name serve:\n%s", out)
	}
	if out, code := runBinary(t, "version"); code != 0 || !strings.HasPrefix(out, "tokensaver ") {
		t.Errorf("version: exit %d %q", code, out)
	}
}

// A non-JSON line on stdio gets a parse error and later requests are still
// answered by the real executable.
func TestServeStdioSurvivesMalformedLine(t *testing.T) {
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "serve", "--root", root)
	cmd.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
not json
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"condense","arguments":{"op":"read","path":"a.txt"}}}
{"jsonrpc":"2.0","id":3,"method":"tools/list"}
`)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve exited with %v\n%s", err, stderr.String())
		}
	case <-time.After(30 * time.Second):
		cmd.Process.Kill()
		t.Fatal("serve did not exit at end of input")
	}
	ids := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		var m struct {
			ID    json.RawMessage `json:"id"`
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("non-protocol stdout line %q", line)
		}
		if m.Error != nil && m.Error.Code == -32700 {
			ids["parse"] = true
		} else {
			ids[string(m.ID)] = true
		}
	}
	for _, want := range []string{"parse", "1", "2", "3"} {
		if !ids[want] {
			t.Errorf("missing response %s in\n%s", want, stdout.String())
		}
	}
}

// New registrations of broad directories are refused by every CLI entry
// point; serve keeps starting and warns.
func TestBroadRootsRefusedForNewRegistrations(t *testing.T) {
	home := os.Getenv("HOME")
	for _, argv := range [][]string{
		{"projects", "add", home},
		{"projects", "add", string(filepath.Separator)},
		{"config", "claude", "--tray", "--root", home},
	} {
		out, code := runBinary(t, argv...)
		if code == 0 || !strings.Contains(out, registry.ErrBroadRoot.Error()) {
			t.Errorf("%v: exit %d\n%s", argv, code, out)
		}
	}
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "serve", "--root", home)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) || !strings.Contains(string(out), "warning: --root") {
		t.Errorf("serve --root home: %v\n%s", err, out)
	}
}
