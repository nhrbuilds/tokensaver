package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runInitOutput(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureOutput(t, func() { err = initCommand(args) })
	return out, err
}

// A genuine tokensaver entry is one a live install writes: the test binary's
// path is not named tokensaver, so detection tests pre-write this form.
const genuineGeminiSetting = `{"theme":"dark","hooks":{"BeforeTool":[{"matcher":"other","hooks":[{"type":"command","command":"/usr/bin/other-hook"}]},{"matcher":"run_shell_command","hooks":[{"type":"command","name":"tokensaver","command":"/usr/local/bin/tokensaver hook gemini"}]}]}}`

func TestGeminiHookInstallPreservesExistingSettings(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	existing := `{"theme":"dark","hooks":{"BeforeTool":[{"matcher":"other","hooks":[{"type":"command","command":"/usr/bin/other-hook"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runInitOutput(t, "--agent", "gemini", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != existing {
		t.Fatalf("dry run changed the file: %s %v", data, err)
	}
	if _, err := runInitOutput(t, "--agent", "gemini", "--yes"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["theme"] != "dark" {
		t.Fatalf("unrelated setting lost: %s", data)
	}
	groups := doc["hooks"].(map[string]any)["BeforeTool"].([]any)
	if len(groups) != 2 {
		t.Fatalf("expected the foreign group plus tokensaver, got %d: %s", len(groups), data)
	}
	foreign := groups[0].(map[string]any)
	if foreign["matcher"] != "other" {
		t.Fatalf("foreign entry changed: %v", foreign)
	}
	added := groups[1].(map[string]any)
	if added["matcher"] != "run_shell_command" {
		t.Fatalf("matcher = %v", added["matcher"])
	}
	cmd := added["hooks"].([]any)[0].(map[string]any)["command"].(string)
	if !strings.HasSuffix(cmd, " hook gemini") {
		t.Fatalf("command = %q", cmd)
	}
}

func TestGeminiHookIdempotentAndUninstall(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(genuineGeminiSetting), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runInitOutput(t, "--agent", "gemini", "--yes")
	if err != nil || !strings.Contains(out, "nothing to do") {
		t.Fatalf("installed settings were not recognised: %q %v", out, err)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "hook gemini") {
		t.Fatalf("file changed: %s", data)
	}
	if _, err := runInitOutput(t, "--agent", "gemini", "--uninstall", "--yes"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hook gemini") {
		t.Fatalf("tokensaver entry survived uninstall: %s", data)
	}
	if !strings.Contains(string(data), "/usr/bin/other-hook") || !strings.Contains(string(data), "dark") {
		t.Fatalf("uninstall removed foreign content: %s", data)
	}
}

func TestGeminiHookDryRunWritesNothing(t *testing.T) {
	home := tempHome(t)
	if _, err := runInitOutput(t, "--agent", "gemini", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".gemini", "settings.json")); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote settings: %v", err)
	}
}

func TestCopilotHookInstallIdempotentAndUninstall(t *testing.T) {
	home := tempHome(t)
	dir := filepath.Join(home, "copilot")
	t.Setenv("COPILOT_HOME", dir)
	path := filepath.Join(dir, "hooks", "tokensaver.json")
	if _, err := runInitOutput(t, "--agent", "copilot", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote hooks: %v", err)
	}
	if _, err := runInitOutput(t, "--agent", "copilot", "--yes"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	groups := doc["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["matcher"] != "Bash" {
		t.Fatalf("unexpected hooks document: %s", data)
	}
	cmd := groups[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
	if !strings.HasSuffix(cmd, " hook copilot") {
		t.Fatalf("command = %q", cmd)
	}
	out, err := runInitOutput(t, "--agent", "copilot", "--yes")
	if err != nil || !strings.Contains(out, "nothing to do") {
		t.Fatalf("install was not idempotent: %q %v", out, err)
	}
	if _, err := runInitOutput(t, "--agent", "copilot", "--uninstall", "--yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("uninstall left the hooks file: %v", err)
	}
}

func TestCopilotHookRefusesForeignFile(t *testing.T) {
	tempProject(t)
	dir := filepath.Join(t.TempDir(), "copilot")
	t.Setenv("COPILOT_HOME", dir)
	path := filepath.Join(dir, "hooks", "tokensaver.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	foreign := `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/bin/other-tool"}]}]}}`
	if err := os.WriteFile(path, []byte(foreign), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runInitOutput(t, "--agent", "copilot", "--yes"); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("a foreign hooks file was overwritten: %v", err)
	}
	out, err := runInitOutput(t, "--agent", "copilot", "--uninstall", "--yes")
	if err != nil || !strings.Contains(out, "not removed") {
		t.Fatalf("uninstall did not refuse a modified file: %q %v", out, err)
	}
	if data, _ := os.ReadFile(path); string(data) != foreign {
		t.Fatalf("foreign file changed: %s", data)
	}
}

func TestCopilotHookProjectScope(t *testing.T) {
	tempProject(t)
	if _, err := runInitOutput(t, "--agent", "copilot", "--scope", "project", "--yes"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(".github", "hooks", "tokensaver.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("project hooks file missing: %v", err)
	}
	if _, err := runInitOutput(t, "--agent", "copilot", "--scope", "project", "--uninstall", "--yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("uninstall left the project hooks file: %v", err)
	}
}

func TestOpenCodePluginInstallIdempotentAndUninstall(t *testing.T) {
	home := tempHome(t)
	config := filepath.Join(home, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "opencode", "plugins", "tokensaver.ts")
	if _, err := runInitOutput(t, "--agent", "opencode", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote the plugin: %v", err)
	}
	if _, err := runInitOutput(t, "--agent", "opencode", "--yes"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tokensaver") || !strings.Contains(string(data), `["rewrite", "--hook-agent=opencode", "--", command]`) {
		t.Fatalf("plugin shim lacks the rewrite delegate: %s", data)
	}
	legacy := strings.Replace(string(data), `"--hook-agent=opencode", `, "", 1)
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runInitOutput(t, "--agent", "opencode", "--yes"); err != nil {
		t.Fatal(err)
	}
	if upgraded, err := os.ReadFile(path); err != nil || string(upgraded) != string(data) {
		t.Fatalf("legacy plugin upgrade failed: %v", err)
	}
	out, err := runInitOutput(t, "--agent", "opencode", "--yes")
	if err != nil || !strings.Contains(out, "nothing to do") {
		t.Fatalf("install was not idempotent: %q %v", out, err)
	}
	if _, err := runInitOutput(t, "--agent", "opencode", "--uninstall", "--yes"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("uninstall left the plugin: %v", err)
	}
}

func TestOpenCodePluginRefusesForeignFile(t *testing.T) {
	home := tempHome(t)
	config := filepath.Join(home, "config")
	t.Setenv("XDG_CONFIG_HOME", config)
	path := filepath.Join(config, "opencode", "plugins", "tokensaver.ts")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	foreign := "// someone else's plugin\n"
	if err := os.WriteFile(path, []byte(foreign), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := runInitOutput(t, "--agent", "opencode", "--yes"); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("foreign plugin was overwritten: %v", err)
	}
	out, err := runInitOutput(t, "--agent", "opencode", "--uninstall", "--yes")
	if err != nil || !strings.Contains(out, "not removed") {
		t.Fatalf("uninstall did not refuse a modified plugin: %q %v", out, err)
	}
	if data, _ := os.ReadFile(path); string(data) != foreign {
		t.Fatalf("foreign plugin changed: %s", data)
	}
}
