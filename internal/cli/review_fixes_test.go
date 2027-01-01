package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tokensaver rewrite must honor the same guards as every hook: the user's
// exclusion list and the kill switch.
func TestRewriteCommandHonorsExclusionsAndKillSwitch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	cfgDir := filepath.Join(home, ".config", "tokensaver")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("exclude_commands = [\"git push\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rewriteCommand([]string{"--", "git push origin main"}); err == nil {
		t.Fatal("an excluded command must not be rewritten")
	}
	t.Setenv("TOKENSAVER_HOOK", "off")
	if err := rewriteCommand([]string{"--", "git status"}); err == nil {
		t.Fatal("the kill switch must stop the rewrite")
	}
}

// When tokensaver is not on PATH the rewrite prefix is the absolute binary
// path, so the agent's shell can still resolve it.
func TestRewriteCommandFallsBackToAbsolutePath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("TOKENSAVER_HOOK", "")
	t.Setenv("PATH", t.TempDir()) // no tokensaver on PATH
	out := captureOutput(t, func() {
		if err := rewriteCommand([]string{"--", "git status"}); err != nil {
			t.Fatalf("git status should rewrite: %v", err)
		}
	})
	if !strings.Contains(out, `" run git status`) {
		t.Fatalf("expected a quoted absolute-path prefix, got %q", out)
	}
	if strings.HasPrefix(out, "tokensaver run ") {
		t.Fatalf("bare prefix survives without PATH: %q", out)
	}
}

// init --mcp --yes must never read stdin, and shell stays off by default.
func TestInitMCPYesNeverPrompts(t *testing.T) {
	tempProject(t)
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })
	w.Close() // any read returns EOF instantly; a prompt would answer ""

	if err := initCommand([]string{"--agent", "claude", "--mcp", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "--allow-shell") {
		t.Fatalf("--yes enabled shell: %s", data)
	}
}

// init --mcp --shell --yes enables shell without reading stdin.
func TestInitMCPShellFlagEnablesShell(t *testing.T) {
	tempProject(t)
	old := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = old })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = oldStdin })
	w.Close()

	if err := initCommand([]string{"--agent", "claude", "--mcp", "--yes", "--shell"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "--allow-shell") {
		t.Fatalf("--shell did not enable shell: %s", data)
	}
}

// Every agent's installed entry is detected and removed, including after
// the embedded binary path changed.
func TestCopilotUninstallAfterBinaryMoved(t *testing.T) {
	home := tempHome(t)
	if err := initCommand([]string{"--agent", "copilot", "--yes"}); err != nil {
		t.Fatal(err)
	}
	hooksFile := filepath.Join(home, ".copilot", "hooks", "tokensaver.json")
	data, err := os.ReadFile(hooksFile)
	if err != nil {
		t.Fatal(err)
	}
	// Replace the JSON-encoded command so resolved symlinks and Windows
	// path escaping cannot turn this upgrade test into a no-op.
	exe, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	command := func(path string) string {
		b, err := json.Marshal(`"` + path + `" hook copilot`)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	old := filepath.Join(home, "previous install", "tokensaver")
	if filepath.Ext(exe) == ".exe" {
		old += ".exe"
	}
	moved := strings.Replace(string(data), command(exe), command(old), 1)
	if moved == string(data) {
		t.Fatal("installed hook command not found")
	}
	if err := os.WriteFile(hooksFile, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "copilot", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hooksFile); !os.IsNotExist(err) {
		t.Fatal("stale hooks file was not removed")
	}
}
