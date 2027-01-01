package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tempProject creates a fresh project directory, switches to it and points
// HOME and USERPROFILE at it, so tests can neither read the user's real
// filters nor write anywhere in the real home.
func tempProject(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Chdir(dir)
}

// initInDir runs initCommand inside a fresh project directory.
func initInDir(t *testing.T, args ...string) {
	t.Helper()
	tempProject(t)
	if err := initCommand(args); err != nil {
		t.Fatal(err)
	}
}

// captureOutput redirects os.Stdout while fn runs and returns what it printed.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	// A single pipe read can silently truncate drafts or close the
	// reader while a longer result is still being written.
	path := filepath.Join(t.TempDir(), "stdout")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	func() {
		os.Stdout = out
		defer func() {
			os.Stdout = previous
			if err := out.Close(); err != nil {
				t.Error(err)
			}
		}()
		fn()
	}()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestInitMCPClaudeProject(t *testing.T) {
	initInDir(t, "--agent", "claude", "--mcp", "--yes")
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	servers, ok := doc["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("no mcpServers map: %s", data)
	}
	entry, ok := servers["tokensaver"].(map[string]any)
	if !ok {
		t.Fatalf("no tokensaver entry: %s", data)
	}
	if entry["command"] == "" {
		t.Fatalf("empty command: %s", data)
	}
	args, _ := entry["args"].([]any)
	if len(args) != 1 || args[0] != "serve" {
		t.Fatalf("args = %v", args)
	}

	// A second run is a no-op.
	out := captureOutput(t, func() {
		if err := initCommand([]string{"--agent", "claude", "--mcp", "--yes"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "nothing to do") {
		t.Fatalf("expected nothing to do, got %q", out)
	}

	// Uninstall removes the entry.
	if err := initCommand([]string{"--agent", "claude", "--mcp", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "tokensaver") {
		t.Fatalf("entry survived uninstall: %s", data)
	}
}

func TestInitMCPClaudePreservesForeignServers(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile(".mcp.json", []byte(`{
  "mcpServers": {
    "other": {"command": "/bin/other", "args": ["x"]},
    "tokensaver": {"command": "/old/tokensaver", "args": ["serve"]}
  }
}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "claude", "--mcp", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(".mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	servers := doc["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Fatalf("foreign entry lost: %s", data)
	}
	entry := servers["tokensaver"].(map[string]any)
	if entry["command"] == "/old/tokensaver" {
		t.Fatalf("stale entry not refreshed: %s", data)
	}
	if _, err := os.Stat(".mcp.json.bak"); err != nil {
		t.Fatalf("no backup written: %v", err)
	}
}

func TestInitMCPOpencode(t *testing.T) {
	initInDir(t, "--agent", "opencode", "--mcp", "--yes")
	data, err := os.ReadFile("opencode.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	servers, ok := doc["mcp"].(map[string]any)["servers"].(map[string]any)
	if !ok {
		t.Fatalf("no mcp map: %s", data)
	}
	entry, ok := servers["tokensaver"].(map[string]any)
	if !ok {
		t.Fatalf("no tokensaver entry: %s", data)
	}
	if entry["type"] != "local" || entry["enabled"] != true {
		t.Fatalf("entry = %v", entry)
	}
	cmd, _ := entry["command"].([]any)
	if len(cmd) != 2 || cmd[1] != "serve" {
		t.Fatalf("command = %v", cmd)
	}

	// Uninstall leaves the rest of the document alone.
	doc["$schema"] = "https://opencode.ai/config.json"
	rewrite, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile("opencode.json", rewrite, 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "opencode", "--mcp", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile("opencode.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "$schema") || strings.Contains(string(data), "tokensaver") {
		t.Fatalf("uninstall damaged the document: %s", data)
	}
}

func TestInitMCPCodexConfigTOML(t *testing.T) {
	home := tempHome(t)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	dir := t.TempDir()
	t.Chdir(dir)
	if err := initCommand([]string{"--agent", "codex", "--mcp", "--yes"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, "[mcp_servers.tokensaver]") ||
		!strings.Contains(text, `command = "`) ||
		!strings.Contains(text, `args = ["serve"]`) {
		t.Fatalf("missing entry: %s", text)
	}
	if !strings.Contains(text, mcpMarkerStart) || !strings.Contains(text, mcpMarkerEnd) {
		t.Fatalf("missing markers: %s", text)
	}

	// Hand-written config around the block survives a refresh.
	manual := "model = \"gpt-5\"\n\n" + text + "\n[features]\nunified_exec = false\n"
	if err := os.WriteFile(path, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "codex", "--mcp", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	text = string(data)
	for _, want := range []string{"model = \"gpt-5\"", "[features]", "unified_exec = false", "[mcp_servers.tokensaver]"} {
		if !strings.Contains(text, want) {
			t.Fatalf("lost %q after refresh: %s", want, text)
		}
	}
	if strings.Count(text, mcpMarkerStart) != 1 {
		t.Fatalf("duplicated block: %s", text)
	}

	// Uninstall removes only the marked block.
	if err := initCommand([]string{"--agent", "codex", "--mcp", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	text = string(data)
	if strings.Contains(text, "tokensaver") || strings.Contains(text, mcpMarkerStart) {
		t.Fatalf("block survived uninstall: %s", text)
	}
	if !strings.Contains(text, "model = \"gpt-5\"") || !strings.Contains(text, "unified_exec = false") {
		t.Fatalf("hand-written config damaged: %s", text)
	}
}

func TestInitMCPCodexRefusesHandEditedEntry(t *testing.T) {
	home := tempHome(t)
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	dir := t.TempDir()
	t.Chdir(dir)
	path := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[mcp_servers.tokensaver]\ncommand = \"/mine\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := initCommand([]string{"--agent", "codex", "--mcp", "--yes"})
	if err == nil || !strings.Contains(err.Error(), "hand-written") {
		t.Fatalf("expected hand-written-table refusal, got %v", err)
	}
}

func TestInitMCPScopeRefusals(t *testing.T) {
	tempProject(t)
	if err := initCommand([]string{"--agent", "claude", "--mcp", "--scope", "user", "--yes"}); err == nil {
		t.Fatal("claude user scope should be refused")
	}
	if err := initCommand([]string{"--agent", "opencode", "--mcp", "--scope", "user", "--yes"}); err == nil {
		t.Fatal("opencode user scope should be refused")
	}
	if err := initCommand([]string{"--agent", "codex", "--mcp", "--scope", "project", "--yes"}); err == nil {
		t.Fatal("codex project scope should be refused")
	}
	if _, err := os.Stat(".mcp.json"); !os.IsNotExist(err) {
		t.Fatalf("refused scope still wrote a file: %v", err)
	}
}

func TestInitMCPDryRunWritesNothing(t *testing.T) {
	initInDir(t, "--agent", "claude", "--mcp", "--dry-run")
	if _, err := os.Stat(".mcp.json"); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote a file: %v", err)
	}
}

// opencode has two integrations: the plugin shim without --mcp, and the MCP
// registration with it.
func TestInitOpencodePlugin(t *testing.T) {
	home := tempHome(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := initCommand([]string{"--agent", "opencode", "--yes"}); err != nil {
		t.Fatal(err)
	}
	plugin := filepath.Join(home, ".config", "opencode", "plugins", "tokensaver.ts")
	data, err := os.ReadFile(plugin)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"tool.execute.before"`) || !strings.Contains(string(data), "execute.before") {
		t.Fatalf("plugin must cover both hook generations:\n%s", data)
	}
	// Idempotent.
	if err := initCommand([]string{"--agent", "opencode", "--yes"}); err != nil {
		t.Fatal(err)
	}
	// Uninstall removes exactly what was installed.
	if err := initCommand([]string{"--agent", "opencode", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(plugin); !os.IsNotExist(err) {
		t.Fatal("plugin file was not removed")
	}
}

// A modified plugin file is never removed or replaced.
func TestInitOpencodeKeepsModifiedPlugin(t *testing.T) {
	home := tempHome(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	dir := filepath.Join(home, ".config", "opencode", "plugins")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	plugin := filepath.Join(dir, "tokensaver.ts")
	if err := os.WriteFile(plugin, []byte("// my own plugin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "opencode", "--yes"}); err == nil {
		t.Fatal("a foreign plugin file must be refused")
	}
	if err := initCommand([]string{"--agent", "opencode", "--uninstall", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(plugin); string(data) != "// my own plugin\n" {
		t.Fatal("the foreign plugin was touched")
	}
}
