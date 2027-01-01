package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/hooks"
)

func promptInput(t *testing.T, value string) {
	t.Helper()
	old, tty := os.Stdin, stdinIsTerminal
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(value); err != nil {
		t.Fatal(err)
	}
	w.Close()
	os.Stdin, stdinIsTerminal = r, func() bool { return true }
	t.Cleanup(func() { os.Stdin, stdinIsTerminal = old, tty; r.Close() })
}

func TestSetupReconfirm(t *testing.T) {
	for _, agent := range []string{"claude", "opencode", "codex"} {
		t.Run(agent, func(t *testing.T) {
			tempProject(t)
			t.Setenv("CODEX_HOME", t.TempDir())
			path, err := mcpFile(agent, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := mcpInit(agent, "", false, false, true, true); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			promptInput(t, "y\ny\n")
			if err := mcpInit(agent, "", false, false, false, false); err != nil {
				t.Fatal(err)
			}
			if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
				t.Fatalf("settings changed: %q %v", after, err)
			}
		})
	}
}
func TestSetupDecline(t *testing.T) {
	for _, answer := range []string{"", "\n", "yesterday\n", "yes"} {
		t.Run(answer, func(t *testing.T) {
			tempProject(t)
			promptInput(t, answer)
			if err := mcpInit("claude", "project", false, false, false, true); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(".mcp.json"); !os.IsNotExist(err) {
				t.Fatal("unexpected write")
			}
		})
	}
}
func TestSetupKeepsEdits(t *testing.T) {
	tempProject(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("COPILOT_HOME", t.TempDir())
	for _, agent := range []string{"opencode", "copilot"} {
		if err := initCommand([]string{"--agent", agent, "--yes"}); err != nil {
			t.Fatal(err)
		}
		path, _ := opencodePluginFile()
		if agent == "copilot" {
			path, _ = copilotHooksFile("user")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, []byte("// user edit\n")...)
		if agent == "copilot" {
			data = []byte(`{"hooks":{"PostToolUse":[],"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"tokensaver hook copilot"}]}]}}`)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		for _, uninstall := range []bool{true, false} {
			args := []string{"--agent", agent, "--yes"}
			if uninstall {
				args = append(args, "--uninstall")
			}
			_ = initCommand(args)
			if got, err := os.ReadFile(path); err != nil || string(data) != string(got) {
				t.Errorf("%s overwrote edits", agent)
			}
		}
	}
}
func TestSetupMixedHooks(t *testing.T) {
	entry := hooks.Entry("tokensaver hook claude")
	entry["hooks"] = append(entry["hooks"].([]any), map[string]any{"type": "command", "command": "other"})
	settings := map[string]any{"hooks": map[string]any{"PreToolUse": []any{entry}}}
	if !hooks.Uninstall(settings) || !jsonEqual(settings, map[string]any{"hooks": map[string]any{"PreToolUse": []any{hooks.Entry("other")}}}) {
		t.Fatal(settings)
	}
}
func TestSetupPrivateStateRequiresSession(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(sessionStatePathEnv, filepath.Join(dir, "daemon.json"))
	t.Setenv(sessionConfigEnv, "")
	t.Setenv(proxyTokenEnv, "invalid")
	if err := proxyServe([]string{"--bind", "127.0.0.1:0"}); err == nil {
		t.Fatal("unexpected serve")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestSetupRefusesMalformedHooks(t *testing.T) {
	for _, doc := range []string{"null", `{"hooks":7}`, `{"hooks":{"PreToolUse":{}}}`, `{"hooks":{"BeforeTool":"mine"}}`} {
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := readSettings(path); err == nil {
			t.Errorf("accepted %s", doc)
		}
	}
}

func TestSetupPreservesCustomToml(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	block := mcpTOMLBlock("/old/tokensaver", false)
	for _, doc := range []string{strings.Replace(block, mcpMarkerEnd, "env = { KEY = 'value' }\n"+mcpMarkerEnd, 1), "description = \"\"\"\n" + block + "\"\"\"\n", block + "startup_timeout_sec=30\n"} {
		if err := os.WriteFile(path, []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
		for _, remove := range []bool{true, false} {
			if _, changed, err := installMCPTOML(path, remove, false); err == nil || changed {
				t.Errorf("would replace custom entry: %s", doc)
			}
		}
	}
}

func TestLongConfirmationIsOneAnswer(t *testing.T) {
	promptInput(t, strings.Repeat("x", 129)+"yes\nno\n")
	first, second := confirm(), confirm()
	if first || second {
		t.Fatal("accepted the tail of an invalid answer")
	}
}

func TestSetupRetainsLargeIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".mcp.json")
	if err := os.WriteFile(path, []byte(`{"id":10000000000000000001}`), 0600); err != nil {
		t.Fatal(err)
	}
	data, changed, err := installMCPJSON(path, "claude", false, false)
	if err != nil || !changed || !strings.Contains(string(data), "10000000000000000001") {
		t.Fatal(string(data), err)
	}
}

func TestRulesKeepBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "AGENTS.md")
	if err := os.WriteFile(path, []byte("keep\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".bak", []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := rulesCommand([]string{"--file", path, "--yes"}); err != nil {
		t.Fatal(err)
	}
	for suffix, want := range map[string]string{".bak": "first", ".bak.1": "keep\n"} {
		data, err := os.ReadFile(path + suffix)
		if err != nil || string(data) != want {
			t.Fatal(string(data), err)
		}
	}
}
