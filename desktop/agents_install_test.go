package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var agentProjectInstallCases = []struct {
	id, top, relative, parent string
}{
	{"kiro", ".kiro", filepath.Join(".kiro", "settings", "mcp.json"), filepath.Join(".kiro", "settings")},
	{"qwen-code", ".qwen", filepath.Join(".qwen", "settings.json"), ".qwen"},
}

func agentWrite(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

func agentBackups(t *testing.T) []string {
	t.Helper()
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(config, "tokensaver", "backups"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func agentTokensaverEntry(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("invalid JSON in %s: %v", path, err)
	}
	entry := doc.Servers["tokensaver"]
	if entry == nil {
		t.Fatalf("tokensaver missing from %s: %s", path, data)
	}
	return entry
}

func agentContainsArg(entry map[string]any, want string) bool {
	args, _ := entry["args"].([]any)
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func agentCheckProjectEntry(t *testing.T, root, path string) {
	t.Helper()
	entry := agentTokensaverEntry(t, path)
	command, _ := entry["command"].(string)
	if command == "" || !agentContainsArg(entry, "--root") || !agentContainsArg(entry, root) ||
		!agentContainsArg(entry, "--no-cache") || agentContainsArg(entry, "--allow-shell") || agentContainsArg(entry, "--auto") {
		t.Fatalf("unexpected tokensaver profile at %s: %#v", path, entry)
	}
}

func agentNoTempFiles(t *testing.T, parent string) {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(parent, ".tokensaver-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("left temporary files: %v", matches)
	}
}

func TestMiniMaxCodeProjectSettings(t *testing.T) {
	root := agentProject(t)
	home := os.Getenv("HOME")
	global := findAgent(t, "", "minimax-code")
	if global.Detected || global.CanEnable || global.Configured || global.Scope != "manual" || global.Path != "" || global.Detail == "" || global.Hook != nil {
		t.Fatalf("unexpected global row: %+v", global)
	}
	if _, err := new(App).EnableAgent("", "minimax-code"); err == nil {
		t.Fatal("installed global MiniMax Code settings")
	}
	state := filepath.Join(home, ".minimax-code")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	if !findAgent(t, "", "minimax-code").Detected {
		t.Fatal("missed ~/.minimax-code")
	}
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		agentWrite(t, filepath.Join(home, "mcode"), "", 0700)
		if !findAgent(t, "", "minimax-code").Detected {
			t.Fatal("missed mcode on PATH")
		}
	}

	path := filepath.Join(root, ".mcp.json")
	info := findAgent(t, root, "minimax-code")
	if !info.CanEnable || info.Configured || info.Scope != "project" || info.Path != path {
		t.Fatalf("unexpected project row: %+v", info)
	}
	original := `{"mcpServers":{"custom":{"command":"secret"}},"counter":9007199254740993}`
	agentWrite(t, path, original, 0600)
	message, err := new(App).EnableAgent(root, "minimax-code")
	if err != nil || strings.Contains(message, "secret") {
		t.Fatalf("install failed or leaked settings: %q (%v)", message, err)
	}
	_, backup, ok := strings.Cut(message, "Backup saved to ")
	saved, err := os.ReadFile(backup)
	if !ok || err != nil || string(saved) != original {
		t.Fatalf("missing original backup: %q (%v)", message, err)
	}
	updated, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(updated, []byte("secret")) || !bytes.Contains(updated, []byte("9007199254740993")) {
		t.Fatalf("lost existing settings: %s (%v)", updated, err)
	}
	agentCheckProjectEntry(t, root, path)
	if entry := agentTokensaverEntry(t, path); entry["type"] != "stdio" {
		t.Fatalf("expected the Claude project layout: %#v", entry)
	}
	row := findAgent(t, root, "minimax-code")
	public, _ := json.Marshal(row)
	if !row.Configured || row.CanEnable || bytes.Contains(public, []byte("secret")) {
		t.Fatalf("unexpected row after install: %s", public)
	}
	if !findAgent(t, root, "claude").Configured {
		t.Fatal("Claude Code should see the shared .mcp.json entry")
	}
	if _, err := new(App).EnableAgent(root, "minimax-code"); err == nil {
		t.Fatal("allowed a second installation")
	}
	if _, err := os.Lstat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("project setup touched global state: %v", err)
	}
	agentNoTempFiles(t, root)
}

func TestAgentProjectFreshInstall(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			if !info.CanEnable || info.Configured || info.Scope != "project" || info.Path != filepath.Join(root, tc.relative) {
				t.Fatalf("unexpected row before install: %+v", info)
			}
			if _, err := os.Lstat(filepath.Dir(info.Path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("settings folder exists before install: %v", err)
			}
			message, err := new(App).EnableAgent(root, tc.id)
			if err != nil {
				t.Fatalf("enable on fresh project failed: %v", err)
			}
			if strings.Contains(message, "Backup saved") {
				t.Fatalf("fresh install reported a backup: %s", message)
			}
			if names := agentBackups(t); len(names) != 0 {
				t.Fatalf("fresh install created backups: %v", names)
			}
			stat, err := os.Stat(filepath.Dir(info.Path))
			if err != nil || !stat.IsDir() {
				t.Fatalf("missing created settings folder: %v", err)
			}
			agentCheckProjectEntry(t, root, info.Path)
			row := findAgent(t, root, tc.id)
			if !row.Configured || row.CanEnable {
				t.Fatalf("unexpected row after install: %+v", row)
			}
		})
	}
}

func TestAgentProjectExistingParent(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			parent := filepath.Dir(info.Path)
			if err := os.MkdirAll(parent, 0700); err != nil {
				t.Fatal(err)
			}
			keep := filepath.Join(filepath.Dir(parent), "keep.txt")
			agentWrite(t, keep, "keep", 0600)
			if message, err := new(App).EnableAgent(root, tc.id); err != nil || strings.Contains(message, "Backup saved") {
				t.Fatalf("enable with existing parent failed: %q (%v)", message, err)
			}
			saved, err := os.ReadFile(keep)
			if err != nil || string(saved) != "keep" {
				t.Fatalf("changed unrelated file: %q (%v)", saved, err)
			}
			agentCheckProjectEntry(t, root, info.Path)
		})
	}
}

func TestAgentProjectPreservesExistingSettings(t *testing.T) {
	cases := map[string]string{
		"kiro":      `{"mcpServers":{"custom":{"command":"secret","autoApprove":[]}},"theme":9007199254740993}`,
		"qwen-code": `{"mcpServers":{"custom":{"command":"secret"}},"model":"keep","timeout":9007199254740993}`,
	}
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			original := cases[tc.id]
			agentWrite(t, info.Path, original, 0600)
			if !findAgent(t, root, tc.id).CanEnable {
				t.Fatal("valid existing settings blocked installation")
			}
			message, err := new(App).EnableAgent(root, tc.id)
			if err != nil || strings.Contains(message, "secret") {
				t.Fatalf("install failed or leaked settings: %q (%v)", message, err)
			}
			_, backup, ok := strings.Cut(message, "Backup saved to ")
			saved, err := os.ReadFile(backup)
			if !ok || err != nil || string(saved) != original {
				t.Fatalf("missing original backup: %q (%v)", message, err)
			}
			updated, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Contains(updated, []byte("secret")) || !bytes.Contains(updated, []byte("custom")) ||
				!bytes.Contains(updated, []byte("9007199254740993")) || bytes.Contains(updated, []byte("--allow-shell")) {
				t.Fatalf("lost existing settings: %s (%v)", updated, err)
			}
			agentCheckProjectEntry(t, root, info.Path)
			row := findAgent(t, root, tc.id)
			public, _ := json.Marshal(row)
			if !row.Configured || row.CanEnable || bytes.Contains(public, []byte("secret")) {
				t.Fatalf("unexpected row after install: %s", public)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
	}
}

func TestAgentProjectExistingRegistration(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			original := `{"mcpServers":{"tokensaver":{"command":"custom"}},"other":1}`
			agentWrite(t, info.Path, original, 0600)
			row := findAgent(t, root, tc.id)
			if !row.Configured || row.CanEnable {
				t.Fatalf("existing registration not detected: %+v", row)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || !strings.Contains(err.Error(), "TokenSaver") {
				t.Fatalf("unexpected repeated install error: %v", err)
			}
			saved, err := os.ReadFile(info.Path)
			if err != nil || string(saved) != original {
				t.Fatalf("modified existing registration: %q (%v)", saved, err)
			}
			if names := agentBackups(t); len(names) != 0 {
				t.Fatalf("created backup for refused install: %v", names)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
	}
}

func TestAgentProjectInvalidSettings(t *testing.T) {
	cases := []struct {
		id, content string
	}{
		{"kiro", `{"mcpServers":[],"password":"secret"}`},
		{"kiro", `{not json "secret"}`},
		{"kiro", `{// comment "password":"secret"}`},
		{"qwen-code", `{"mcpServers":[],"password":"secret"}`},
		{"qwen-code", `{"mcpServers":{"custom":{}},broken"secret"}`},
		{"qwen-code", `{// comment "password":"secret"}`},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			agentWrite(t, info.Path, tc.content, 0600)
			row := findAgent(t, root, tc.id)
			public, _ := json.Marshal(row)
			if row.Configured || row.CanEnable || row.Detail == "" || bytes.Contains(public, []byte("secret")) {
				t.Fatalf("unexpected row for invalid settings: %s", public)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatalf("unexpected invalid settings error: %v", err)
			}
			saved, err := os.ReadFile(info.Path)
			if err != nil || string(saved) != tc.content {
				t.Fatalf("overwrote invalid settings: %q (%v)", saved, err)
			}
			if names := agentBackups(t); len(names) != 0 {
				t.Fatalf("created backup for invalid settings: %v", names)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
	}
}

// Some Windows filesystems accept Chmod on directories but leave the
// writable bit set. Check the fixture before testing the install decision.
func readOnlyAgentDirectory(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0700) })
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && info.Mode().Perm()&0200 != 0 {
		t.Skip("directory read-only attribute not supported by this filesystem")
	}
}

func TestAgentProjectReadOnly(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id+"/project-folder", func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			readOnlyAgentDirectory(t, root)
			row := findAgent(t, root, tc.id)
			if row.CanEnable || row.Configured || !strings.Contains(row.Detail, "read-only") {
				t.Fatalf("read-only project still offered install: %+v", row)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || !strings.Contains(err.Error(), "read-only") {
				t.Fatalf("unexpected read-only project error: %v", err)
			}
			if _, err := os.Lstat(filepath.Dir(info.Path)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("created settings folder in read-only project: %v", err)
			}
		})
		t.Run(tc.id+"/settings-file", func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			original := `{"mcpServers":{"keep":{"command":"x"}}}`
			agentWrite(t, info.Path, original, 0400)
			t.Cleanup(func() { _ = os.Chmod(info.Path, 0600) })
			row := findAgent(t, root, tc.id)
			if row.CanEnable || row.Configured || !strings.Contains(row.Detail, "read-only") {
				t.Fatalf("read-only settings file still offered install: %+v", row)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || !strings.Contains(err.Error(), "read-only") {
				t.Fatalf("unexpected read-only file error: %v", err)
			}
			saved, err := os.ReadFile(info.Path)
			if err != nil || string(saved) != original {
				t.Fatalf("modified read-only file: %q (%v)", saved, err)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
		t.Run(tc.id+"/settings-folder", func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			parent := filepath.Dir(info.Path)
			if err := os.MkdirAll(parent, 0700); err != nil {
				t.Fatal(err)
			}
			readOnlyAgentDirectory(t, parent)
			row := findAgent(t, root, tc.id)
			if row.CanEnable || row.Configured || !strings.Contains(row.Detail, "read-only") {
				t.Fatalf("read-only settings folder still offered install: %+v", row)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || !strings.Contains(err.Error(), "read-only") {
				t.Fatalf("unexpected read-only folder error: %v", err)
			}
			if _, err := os.Lstat(info.Path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("created file in read-only folder: %v", err)
			}
		})
	}
}

func TestAgentProjectRedirectedDirectory(t *testing.T) {
	t.Run("kiro/.kiro", func(t *testing.T) {
		root := agentProject(t)
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, ".kiro")); err != nil {
			t.Skip(err)
		}
		row := findAgent(t, root, "kiro")
		if row.CanEnable || row.Configured || row.Detail == "" {
			t.Fatalf("redirected .kiro still offered install: %+v", row)
		}
		if _, err := new(App).EnableAgent(root, "kiro"); err == nil {
			t.Fatal("installed through redirected .kiro")
		}
		if _, err := os.Lstat(filepath.Join(outside, "settings")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("wrote into redirected directory: %v", err)
		}
	})
	t.Run("kiro/settings", func(t *testing.T) {
		root := agentProject(t)
		kiroDir := filepath.Join(root, ".kiro")
		if err := os.Mkdir(kiroDir, 0700); err != nil {
			t.Fatal(err)
		}
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(kiroDir, "settings")); err != nil {
			t.Skip(err)
		}
		row := findAgent(t, root, "kiro")
		if row.CanEnable || row.Configured || row.Detail == "" {
			t.Fatalf("redirected settings folder still offered install: %+v", row)
		}
		if _, err := new(App).EnableAgent(root, "kiro"); err == nil {
			t.Fatal("installed through redirected settings folder")
		}
		if _, err := os.Lstat(filepath.Join(outside, "mcp.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("wrote into redirected settings folder: %v", err)
		}
	})
	t.Run("qwen-code/.qwen", func(t *testing.T) {
		root := agentProject(t)
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, ".qwen")); err != nil {
			t.Skip(err)
		}
		row := findAgent(t, root, "qwen-code")
		if row.CanEnable || row.Configured || row.Detail == "" {
			t.Fatalf("redirected .qwen still offered install: %+v", row)
		}
		if _, err := new(App).EnableAgent(root, "qwen-code"); err == nil {
			t.Fatal("installed through redirected .qwen")
		}
		if _, err := os.Lstat(filepath.Join(outside, "settings.json")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("wrote into redirected qwen folder: %v", err)
		}
	})
	t.Run("kiro/settings-file", func(t *testing.T) {
		root := agentProject(t)
		info := findAgent(t, root, "kiro")
		parent := filepath.Dir(info.Path)
		if err := os.MkdirAll(parent, 0700); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "mcp.json")
		if err := os.WriteFile(outside, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, info.Path); err != nil {
			t.Skip(err)
		}
		row := findAgent(t, root, "kiro")
		if row.CanEnable || row.Configured || row.Detail == "" {
			t.Fatalf("redirected settings file still offered install: %+v", row)
		}
		if _, err := new(App).EnableAgent(root, "kiro"); err == nil {
			t.Fatal("installed through redirected settings file")
		}
		saved, err := os.ReadFile(outside)
		if err != nil || string(saved) != "{}" {
			t.Fatalf("modified redirected settings file: %q (%v)", saved, err)
		}
	})
}

func TestAgentProjectConfinement(t *testing.T) {
	root := agentProject(t)
	app := new(App)
	profile, err := app.AgentProfile(root, "kiro")
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(filepath.Dir(root), "outside-project")
	info := AgentInfo{ID: "kiro", Scope: "project", Path: filepath.Join(outside, ".kiro", "settings", "mcp.json")}
	if _, err := installAgent(root, info, []byte(profile)); err == nil {
		t.Fatal("installed outside project root")
	}
	if _, err := os.Lstat(outside); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created files outside project root: %v", err)
	}
	inside := AgentInfo{ID: "kiro", Scope: "project", Path: filepath.Join(root, ".kiro", "settings", "mcp.json")}
	if _, err := installAgent("", inside, []byte(profile)); err == nil {
		t.Fatal("installed project settings without a project root")
	}
	if _, err := os.Lstat(filepath.Join(root, ".kiro")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created project settings without root: %v", err)
	}
	unknown := AgentInfo{ID: "mystery", Scope: "project", Path: filepath.Join(root, "mystery.json")}
	if _, err := installAgent(root, unknown, []byte(profile)); err == nil {
		t.Fatal("installed unsupported project target")
	}
	if _, err := os.Lstat(unknown.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("created unsupported settings file: %v", err)
	}
}

func TestAgentProjectConcurrentChange(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			original := `{"mcpServers":{"keep":{"command":"old"}}}`
			concurrent := `{"mcpServers":{"keep":{"command":"changed"}},"extra":true}`
			agentWrite(t, info.Path, original, 0600)
			var hookErr error
			agentBeforeCommit = func() {
				hookErr = os.WriteFile(info.Path, []byte(concurrent), 0600)
			}
			t.Cleanup(func() { agentBeforeCommit = nil })
			if _, err := new(App).EnableAgent(root, tc.id); err == nil || !strings.Contains(err.Error(), "changed during setup") {
				t.Fatalf("unexpected concurrent modification error: %v", err)
			}
			if hookErr != nil {
				t.Fatal(hookErr)
			}
			saved, err := os.ReadFile(info.Path)
			if err != nil || string(saved) != concurrent {
				t.Fatalf("overwrote concurrent settings: %q (%v)", saved, err)
			}
			if bytes.Contains(saved, []byte("tokensaver")) {
				t.Fatalf("installed over concurrent settings: %s", saved)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
	}
}

func TestAgentProjectRepeatedInstallation(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			info := findAgent(t, root, tc.id)
			if _, err := new(App).EnableAgent(root, tc.id); err != nil {
				t.Fatal(err)
			}
			installed, err := os.ReadFile(info.Path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := new(App).EnableAgent(root, tc.id); err == nil {
				t.Fatal("allowed repeated installation")
			}
			again, err := os.ReadFile(info.Path)
			if err != nil || !bytes.Equal(again, installed) {
				t.Fatalf("repeated installation changed settings: %v", err)
			}
			if names := agentBackups(t); len(names) != 0 {
				t.Fatalf("repeated installation created backups: %v", names)
			}
			agentNoTempFiles(t, filepath.Dir(info.Path))
		})
	}
}

func TestAgentProjectInstallCancellation(t *testing.T) {
	for _, tc := range agentProjectInstallCases {
		t.Run(tc.id, func(t *testing.T) {
			root := agentProject(t)
			app := new(App)
			row := findAgent(t, root, tc.id)
			if !row.CanEnable || row.Configured {
				t.Fatalf("unexpected row before preview: %+v", row)
			}
			// Opening the confirmation dialog generates a profile. Cancelling
			// must leave the project untouched.
			if _, err := app.AgentProfile(root, tc.id); err != nil {
				t.Fatal(err)
			}
			if _, err := app.Agents(root); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(root, tc.top)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("preview created project settings folder: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(root, tc.parent)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("preview created settings folder: %v", err)
			}
			again := findAgent(t, root, tc.id)
			if again.Configured || !again.CanEnable || again.Path != row.Path {
				t.Fatalf("cancelled preview changed row: %+v", again)
			}
		})
	}
}
