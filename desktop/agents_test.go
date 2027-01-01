package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"tokensaver/desktop/companion"
	"tokensaver/internal/cli"
	"tokensaver/internal/hooks"
)

// Exercise the same CLI profile generator used by the packaged desktop app.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "config" {
		cli.Main()
		return
	}
	os.Exit(m.Run())
}

func agentProject(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA", "CODEX_HOME", "PATH"} {
		t.Setenv(key, home)
	}
	for _, key := range []string{"VIBE_HOME", "CLAUDE_CONFIG_DIR", "COPILOT_HOME", "CLINE_DATA_DIR", "CLINE_MCP_SETTINGS_PATH"} {
		t.Setenv(key, "")
	}
	path := filepath.Join(home, "project with spaces")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := new(App).Project(path)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func findAgent(t *testing.T, root, id string) AgentInfo {
	t.Helper()
	list, err := new(App).Agents(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range list {
		if agent.ID == id {
			return agent
		}
	}
	t.Fatalf("missing agent %s", id)
	return AgentInfo{}
}

func TestKiroLocalInstallations(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux installation paths and executable permissions")
	}
	root := agentProject(t)
	home := os.Getenv("HOME")
	ide := filepath.Join(home, ".kiro", "Kiro", "kiro")
	cli := filepath.Join(home, ".local", "bin", "kiro-cli")
	for _, path := range []string{ide, cli} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		ide, cli os.FileMode
		name     string
	}{
		{0600, 0600, "Kiro"},
		{0700, 0600, "Kiro IDE"},
		{0600, 0700, "Kiro CLI"},
		{0700, 0700, "Kiro IDE & CLI"},
	} {
		if err := os.Chmod(ide, tc.ide); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(cli, tc.cli); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{"", root} {
			row := findAgent(t, dir, "kiro")
			if row.Name != tc.name || row.Detected != (tc.name != "Kiro") || row.Configured {
				t.Fatal(row)
			}
		}
	}
	if _, err := new(App).EnableAgent("", "kiro"); err != nil {
		t.Fatal(err)
	}
	row := findAgent(t, root, "kiro")
	if !row.Configured || row.CanEnable || row.Path != filepath.Join(home, ".kiro", "settings", "mcp.json") {
		t.Fatal(row)
	}
}

func TestAgentSetup(t *testing.T) {
	for _, id := range []string{"codex", "claude", "opencode", "claude-desktop"} {
		t.Run(id, func(t *testing.T) {
			if id == "claude-desktop" && runtime.GOOS != "windows" {
				t.Skip("Windows configuration")
			}
			root := agentProject(t)
			app := new(App)
			if id == "claude-desktop" {
				if err := os.Mkdir(filepath.Join(os.Getenv("APPDATA"), "Claude"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			info := findAgent(t, root, id)
			if !info.CanEnable || info.Configured {
				t.Fatal(info)
			}
			if err := os.MkdirAll(filepath.Dir(info.Path), 0700); err != nil {
				t.Fatal(err)
			}
			original := []byte(`{"mcpServers":{"other":{"password":"secret"}},"counter":9007199254740993}`)
			switch id {
			case "codex":
				original = []byte("# keep\n[mcp_servers.other]\npassword = 'secret'")
			case "opencode":
				original = []byte(`{"mcp":{"other":{"password":"secret"}}}`)
			}
			if err := os.WriteFile(info.Path, original, 0600); err != nil {
				t.Fatal(err)
			}
			message, err := app.EnableAgent(root, id)
			if err != nil {
				t.Fatal(err)
			}
			_, backup, ok := strings.Cut(message, "Backup saved to ")
			saved, err := os.ReadFile(backup)
			if !ok || err != nil || !bytes.Equal(saved, original) {
				t.Fatalf("missing original backup: %s (%v)", message, err)
			}
			updated, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Contains(updated, []byte("secret")) || !bytes.Contains(updated, []byte("--inspect")) || !bytes.Contains(updated, []byte("--no-cache")) || bytes.Contains(updated, []byte("--allow-shell")) {
				t.Fatalf("unexpected configuration (%v)", err)
			}
			if id == "opencode" {
				var client struct {
					MCP struct {
						Tokensaver struct {
							Command []string
						}
					}
				}
				if err := json.Unmarshal(updated, &client); err != nil || len(client.MCP.Tokensaver.Command) < 2 || client.MCP.Tokensaver.Command[1] != "serve" {
					t.Fatal("missing command in flat OpenCode map", err)
				}
			}
			result := findAgent(t, root, id)
			if !result.Configured || result.CanEnable || result.Path != info.Path {
				t.Fatal(result)
			}
			public, _ := json.Marshal(result)
			if bytes.Contains(public, []byte("secret")) {
				t.Fatal("leaked config to webview")
			}
			if _, err := app.EnableAgent(root, id); err == nil {
				t.Fatal("allowed a second installation")
			}
			again, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Equal(again, updated) {
				t.Fatal("replaced an existing registration")
			}
		})
	}
}

func TestAgentDetectionAndScope(t *testing.T) {
	root := agentProject(t)
	if info := findAgent(t, "", "claude"); info.CanEnable || info.Configured || info.Detected {
		t.Fatal(info)
	}
	if err := os.Mkdir(filepath.Join(os.Getenv("HOME"), ".claude"), 0700); err != nil {
		t.Fatal(err)
	}
	if info := findAgent(t, "", "claude"); !info.Detected || info.CanEnable || info.Scope != "manual" {
		t.Fatal(info)
	}
	path := filepath.Join(os.Getenv("CODEX_HOME"), "config.toml")
	if err := os.WriteFile(path, []byte("[mcp_servers.tokensaver]\ncommand = 'custom'"), 0600); err != nil {
		t.Fatal(err)
	}
	if info := findAgent(t, root, "codex"); !info.Configured || info.Scope != "user" || info.Path != path || info.CanEnable {
		t.Fatal(info)
	}
	for _, pair := range [][2]string{{root, "codex"}, {root, "zcode"}, {root, "../bad"}, {"", "claude"}, {os.Getenv("HOME"), "opencode"}} {
		if _, err := new(App).EnableAgent(pair[0], pair[1]); err == nil {
			t.Fatal(pair)
		}
	}
}

func TestNewAgentSettings(t *testing.T) {
	root := agentProject(t)
	for _, id := range []string{"claude", "codex", "opencode"} {
		info := findAgent(t, root, id)
		if _, err := os.Stat(info.Path); !os.IsNotExist(err) {
			t.Fatalf("discovery created %s", info.Path)
		}
		message, err := new(App).EnableAgent(root, id)
		if err != nil || strings.Contains(message, "Backup saved") {
			t.Fatal(message, err)
		}
		if !findAgent(t, root, id).Configured {
			t.Fatal("missing entry", id)
		}
	}
}

func TestAgentConflicts(t *testing.T) {
	for _, doc := range []string{
		`{"password":"secret",broken}`, `{"mcpServers":[]}`,
		`{"mcpServers":{}, "mcpServers":{"tokensaver":{}}}`,
		`{"mcpServers":{"tokensaver":{"command":"custom"}}}`,
		`{"mcp":{"tokensaver":{}, "servers":{}}}`,
		`{"mcp":{"servers":{"tokensaver":{}}}}`,
		`{"mcp":{"tokensaver":{}}}`,
	} {
		id := "claude"
		if strings.HasPrefix(doc, `{"mcp":`) {
			id = "opencode"
		}
		info := findAgent(t, agentProject(t), id)
		if err := os.WriteFile(info.Path, []byte(doc), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := new(App).EnableAgent(filepath.Dir(info.Path), id); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unexpected error", err)
		}
		data, err := os.ReadFile(info.Path)
		if err != nil || string(data) != doc {
			t.Fatal("overwrote user config")
		}
	}
}

func TestAgentSymlink(t *testing.T) {
	root := agentProject(t)
	other := filepath.Join(t.TempDir(), "other.json")
	if err := os.WriteFile(other, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(root, ".mcp.json")); err != nil {
		t.Skip(err)
	}
	if _, err := new(App).EnableAgent(root, "claude"); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestAgentAutomaticProfiles(t *testing.T) {
	root := agentProject(t)
	app := new(App)
	agents, err := app.Agents("")
	if err != nil || len(agents) != 20 {
		t.Fatal(agents, err)
	}
	projectAgents, err := app.Agents(root)
	if err != nil || len(projectAgents) != len(agents) {
		t.Fatal(projectAgents, err)
	}
	for i, info := range agents {
		t.Run(info.ID, func(t *testing.T) {
			fixed := projectAgents[i]
			if fixed.ID != info.ID || info.Guide == "" || fixed.Guide != info.Guide {
				t.Fatal("missing project guide", info.ID)
			}
			direct, err := app.AgentProfile(root, info.ID)
			if err != nil || !strings.Contains(direct, "--root") || !strings.Contains(direct, "--no-cache") || strings.Contains(direct, "--auto") {
				t.Fatalf("bad project profile %s %v", direct, err)
			}
			if fixed.CanEnable && fixed.ID != "claude-desktop" && !strings.HasPrefix(fixed.Path, root+string(filepath.Separator)) {
				t.Fatal("project setup would write user file", fixed)
			}
			profile, err := app.AgentProfile("", info.ID)
			if err != nil || !strings.Contains(profile, "bridge") || !strings.Contains(profile, "--auto") ||
				strings.Contains(profile, "--root") || strings.Contains(profile, "Bearer") ||
				strings.Contains(profile, "--workspace") != (info.ID == "claude-desktop") {
				t.Fatalf("bad automatic profile %s %v", profile, err)
			}
			switch info.ID {
			case "codex":
				if !strings.Contains(profile, "[mcp_servers.tokensaver]") {
					t.Fatal(profile)
				}
			case "vibe":
				if !strings.Contains(profile, "[[mcp_servers]]") || !strings.Contains(profile, "stdio") {
					t.Fatal(profile)
				}
			case "zed":
				if !strings.Contains(profile, `"context_servers"`) || strings.Contains(profile, `"mcpServers"`) {
					t.Fatal(profile)
				}
			case "vscode":
				if !strings.Contains(profile, `"servers"`) || strings.Contains(profile, `"mcpServers"`) {
					t.Fatal(profile)
				}
			case "copilot":
				if !strings.Contains(profile, `"local"`) || !strings.Contains(profile, `"tools"`) {
					t.Fatal(profile)
				}
			case "opencode":
				if !strings.Contains(profile, `"pool": false`) || !strings.Contains(profile, `"cwd": "."`) {
					t.Fatal(profile)
				}
			default:
				if !json.Valid([]byte(profile)) || !strings.Contains(profile, `"mcpServers"`) {
					t.Fatal(profile)
				}
			}
			if info.Scope == "manual" {
				if _, err := app.EnableAgent("", info.ID); err == nil || info.CanEnable || info.Detail == "" {
					t.Fatal(info)
				}
				return
			}
			if !info.CanEnable || info.Scope != "user" || !filepath.IsAbs(info.Path) {
				t.Fatal(info)
			}
			if _, err := os.Stat(info.Path); !os.IsNotExist(err) {
				t.Fatal("discovery or preview created settings", info)
			}
			if _, err := app.EnableAgent("", info.ID); err != nil {
				t.Fatal(err)
			}
			written, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Contains(written, []byte("--auto")) {
				t.Fatal(info, err)
			}
			if !findAgent(t, "", info.ID).Configured {
				t.Fatal("missing bridge", info)
			}
			if _, err := app.EnableAgent("", info.ID); err == nil {
				t.Fatal("overwrote existing profile")
			}
		})
	}
	for _, id := range []string{"codex", "opencode"} {
		if entry := findAgent(t, root, id); entry.CanEnable || !entry.Configured || entry.Scope != "user" {
			t.Fatal(entry)
		}
	}
	if _, err := app.AgentProfile("", "../bad"); err == nil {
		t.Fatal("accepted unsupported agent")
	}
}

func TestAgentPreserveUserSettings(t *testing.T) {
	for id, original := range map[string]string{
		"vibe":      "# keep\n[[mcp_servers]]\nname = 'existing'\ncommand = 'secret'\n",
		"opencode":  `{"mcp":{"servers":{"existing":{"password":"secret"}}},"other":9007199254740993}`,
		"kiro":      `{"mcpServers":{"custom":{"command":"secret","autoApprove":[]}}}`,
		"qwen-code": `{"mcpServers":{"custom":{"command":"secret"}}}`,
		"gemini":    `{"mcpServers":{"existing":{"password":"secret"}},"other":9007199254740993}`,
	} {
		t.Run(id, func(t *testing.T) {
			agentProject(t)
			info := findAgent(t, "", id)
			if err := os.MkdirAll(filepath.Dir(info.Path), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(info.Path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			message, err := new(App).EnableAgent("", id)
			if err != nil || strings.Contains(message, "secret") {
				t.Fatal(message, err)
			}
			_, backup, ok := strings.Cut(message, "Backup saved to ")
			saved, err := os.ReadFile(backup)
			if !ok || err != nil || string(saved) != original {
				t.Fatal("missing original", message, err)
			}
			updated, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Contains(updated, []byte("secret")) || !bytes.Contains(updated, []byte("--auto")) {
				t.Fatal("lost settings", err)
			}
			info = findAgent(t, "", id)
			public, _ := json.Marshal(info)
			if !info.Configured || info.CanEnable || bytes.Contains(public, []byte("secret")) {
				t.Fatal(info)
			}
		})
	}
}

func TestAgentAmbiguousSettings(t *testing.T) {
	agentProject(t)
	path := findAgent(t, "", "opencode").Path
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+"c", []byte(`{// secret}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := new(App).EnableAgent("", "opencode"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("unexpected error", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created competing config")
	}
}

func TestAgentUserStateIsReadOnly(t *testing.T) {
	root := agentProject(t)
	info := findAgent(t, "", "claude")
	original := []byte(`{"mcpServers":{"tokensaver":{"command":"custom"}},"apiKey":"secret"}`)
	if err := os.WriteFile(info.Path, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"", root} {
		row := findAgent(t, scope, "claude")
		public, _ := json.Marshal(row)
		if row.CanEnable || !row.Configured || bytes.Contains(public, []byte("secret")) {
			t.Fatal(row)
		}
		if _, err := new(App).EnableAgent(scope, "claude"); err == nil {
			t.Fatal("allowed a second registration")
		}
	}
	saved, err := os.ReadFile(info.Path)
	if err != nil || !bytes.Equal(saved, original) {
		t.Fatal("modified live Claude Code state", err)
	}
}

func TestAgentSharedAndSeparateSettings(t *testing.T) {
	root := agentProject(t)
	home := os.Getenv("HOME")
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"mcpServers":{"tokensaver":{"command":"custom"}}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("CLINE_DATA_DIR", filepath.Join(home, "other"))
	cli := filepath.Join(home, "other", "settings", "cline_mcp_settings.json")
	write(cli)
	if a := findAgent(t, "", "cline"); !a.Configured || a.Path != cli {
		t.Fatal(a)
	}
	if a := findAgent(t, "", "cline-vscode"); a.Detected || a.Configured || a.CanEnable {
		t.Fatal(a)
	}
	t.Setenv("CLINE_MCP_SETTINGS_PATH", filepath.Join(home, "override.json"))
	if a := findAgent(t, "", "cline"); a.Configured || a.Path != os.Getenv("CLINE_MCP_SETTINGS_PATH") {
		t.Fatal(a)
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(configDir, "devin", "mcp_config.json"))
	if a := findAgent(t, "", "windsurf"); a.Detected || a.Configured {
		t.Fatal(a)
	}
	if err := os.MkdirAll(filepath.Join(home, ".codeium", "windsurf"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"windsurf", "devin"} {
		for _, dir := range []string{"", root} {
			if a := findAgent(t, dir, id); !a.Configured || a.CanEnable {
				t.Fatal(a)
			}
		}
	}
}

// Every catalog entry should be usable from the README without guessing
// a different agent name or looking up a generic JSON format.
func TestAgentSetupGuide(t *testing.T) {
	root := agentProject(t)
	rows, err := new(App).Agents(root)
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		cmd := "`tokensaver config " + row.ID + " --stdio`"
		if !bytes.Contains(guide, []byte(cmd)) {
			t.Errorf("missing %s in README", cmd)
		}
	}
}

func writeUserHook(t *testing.T, path string, commands ...string) []byte {
	t.Helper()
	entries := []any{map[string]any{"matcher": "Bash", "hooks": []any{
		map[string]any{"type": "command", "command": "secret-linter --token abc"},
	}}}
	for _, command := range commands {
		entries = append(entries, hooks.Entry(command))
	}
	data, err := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": entries}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return data
}

// userHookOf also checks that no hook command line reaches the webview.
func userHookOf(t *testing.T, root, id string) HookInfo {
	t.Helper()
	row := findAgent(t, root, id)
	if row.Hook == nil {
		t.Fatalf("missing hook status for %s", id)
	}
	public, _ := json.Marshal(row)
	if bytes.Contains(public, []byte("secret-linter")) || bytes.Contains(public, []byte("old-checkout")) {
		t.Fatalf("leaked a hook command: %s", public)
	}
	return *row.Hook
}

func TestAgentHookStatus(t *testing.T) {
	root := agentProject(t)
	home := os.Getenv("HOME")
	claudeHooks := filepath.Join(home, ".claude", "settings.json")
	codexHooks := filepath.Join(os.Getenv("CODEX_HOME"), "hooks.json")
	current, err := companion.Path()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(current); err == nil {
		current = resolved
	}
	name := "tokensaver"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}

	for _, id := range []string{"claude", "codex"} {
		hook := userHookOf(t, "", id)
		if hook.Status != "none" || hook.Repair != "" || !strings.Contains(hook.Detail, "MCP") {
			t.Fatal(hook)
		}
		if _, err := os.Stat(hook.Path); !os.IsNotExist(err) {
			t.Fatal("inspection created", hook.Path)
		}
	}
	if findAgent(t, "", "opencode").Hook != nil {
		t.Fatal("reported a hook for an agent without one")
	}

	// A checkout that moved leaves the hook pointing at its old build.
	stale := filepath.Join(home, "old-checkout", name)
	original := writeUserHook(t, claudeHooks, `"`+stale+`" hook claude`)
	for _, dir := range []string{"", root} {
		hook := userHookOf(t, dir, "claude")
		if hook.Status != "stale" || hook.Path != claudeHooks ||
			hook.Repair != "tokensaver init --agent claude" {
			t.Fatal(hook)
		}
		if row := findAgent(t, dir, "claude"); row.Configured {
			t.Fatal("reported the hook as an MCP entry", row)
		}
	}
	if saved, err := os.ReadFile(claudeHooks); err != nil || !bytes.Equal(saved, original) {
		t.Fatal("modified live hook settings", err)
	}

	// A bare name resolves through PATH, which has no tokensaver here.
	writeUserHook(t, codexHooks, "tokensaver hook codex")
	if hook := userHookOf(t, "", "codex"); hook.Status != "stale" {
		t.Fatal(hook)
	}

	other := filepath.Join(home, "other", name)
	if err := os.MkdirAll(filepath.Dir(other), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, nil, 0700); err != nil {
		t.Fatal(err)
	}
	writeUserHook(t, codexHooks, `"`+other+`" hook codex`)
	if hook := userHookOf(t, "", "codex"); hook.Status != "other" || hook.Repair != "" {
		t.Fatal(hook)
	}

	if err := os.WriteFile(codexHooks, []byte(`{"hooks":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if hook := userHookOf(t, "", "codex"); hook.Status != "unreadable" || hook.Repair != "" {
		t.Fatal(hook)
	}

	link := filepath.Join(home, "bin", name)
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(current, link); err != nil {
		t.Log("skipping the current binary case:", err)
	} else {
		writeUserHook(t, codexHooks, `"`+link+`" hook codex`)
		if hook := userHookOf(t, "", "codex"); hook.Status != "installed" || hook.Repair != "" {
			t.Fatal(hook)
		}
	}

	// Claude reads CLAUDE_CONFIG_DIR, but init edits ~/.claude/settings.json.
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "custom"))
	writeUserHook(t, filepath.Join(home, "custom", "settings.json"), `"`+stale+`" hook claude`)
	if hook := userHookOf(t, "", "claude"); hook.Status != "stale" || hook.Repair != "" || !strings.Contains(hook.Detail, "manually") {
		t.Fatal(hook)
	}
}

// Drive the same review and confirmation as the Desktop.
func (a *App) EnableAgent(root, id string) (string, error) {
	r, err := a.ReviewConfig(root, id, "standard")
	if err != nil {
		return "", err
	}
	return a.ConfirmConfig(r.ID)
}
