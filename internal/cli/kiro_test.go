package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tokensaver/internal/registry"
)

func TestKiroMCPRegistration(t *testing.T) {
	tempProject(t)
	path := filepath.Join(".kiro", "settings", "mcp.json")
	init := func(extra ...string) string {
		t.Helper()
		return captureOutput(t, func() {
			args := append([]string{"init", "--agent", "kiro", "--mcp", "--yes"}, extra...)
			if err := Run(args); err != nil {
				t.Fatal(err)
			}
		})
	}
	init("--dry-run")
	if _, err := os.Stat(".kiro"); !os.IsNotExist(err) {
		t.Fatal("dry run changed files", err)
	}
	for _, args := range [][]string{{"init", "--agent", "kiro", "--yes"}, {"init", "--agent", "kiro", "--mcp", "--scope", "user", "--yes"}} {
		if Run(args) == nil {
			t.Fatal("unexpected setup", args)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	const other = `{"other":9007199254740993,"mcpServers":{"local":{"command":"other"}}}`
	if err := os.WriteFile(path, []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	init()
	if !strings.Contains(init(), "nothing to do") {
		t.Fatal("not idempotent")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Servers map[string]struct {
			Command string
			Args    []string
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	entry := config.Servers["tokensaver"]
	if !filepath.IsAbs(entry.Command) || !slices.Equal(entry.Args, []string{"serve", "--inspect", "--no-cache"}) || config.Servers["local"].Command != "other" {
		t.Fatal(string(data))
	}
	if !strings.Contains(captureOutput(t, func() { checkMCPRegistrations(".") }), "ok kiro MCP entry") {
		t.Fatal("doctor missed registration")
	}
	if !strings.Contains(init("--show"), "project MCP entry found") {
		t.Fatal("status missed registration")
	}
	init("--uninstall")
	if !strings.Contains(init("--show"), "no project MCP entry detected") {
		t.Fatal("status missed removal")
	}
	data, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "tokensaver") || !strings.Contains(string(data), "9007199254740993") || !strings.Contains(string(data), "local") {
		t.Fatal(string(data), err)
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil || string(backup) != other {
		t.Fatal("missing backup", err)
	}
	custom := []byte(`{"mcpServers":{"tokensaver":{"command":"custom"}}}`)
	if err := os.WriteFile(path, custom, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"init", "--agent", "kiro", "--mcp", "--yes"}); err == nil {
		t.Fatal("custom entry replaced")
	}
}

func TestKiroProfilesAndGuidance(t *testing.T) {
	tempProject(t)
	e := registry.Endpoint{Root: "/my project", Token: "key"}
	for _, opts := range []profileOptions{{stdio: true}, {bridgePort: 8765}, {}} {
		v := profile(e, "kiro", "/opt/tokensaver", "test", opts)["mcpServers"].(object)["test"].(object)
		if v["type"] != nil {
			t.Fatal(v)
		}
		if opts.stdio || opts.bridgePort != 0 {
			if v["command"] != "/opt/tokensaver" || v["headers"] != nil {
				t.Fatal(v)
			}
		} else if v["url"] != e.URL() || v["headers"].(map[string]string)["Authorization"] != "Bearer key" {
			t.Fatal(v)
		}
	}
	if err := Run([]string{"rules", "--agent", "kiro", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(".kiro", "steering", "tokensaver.md"))
	if err != nil || !strings.Contains(string(data), "@tokensaver/condense") {
		t.Fatal(string(data), err)
	}
	if err := os.WriteFile("theme.ini", []byte("size=9\n"), 0600); err != nil {
		t.Fatal(err)
	}
	draft := captureOutput(t, func() {
		if err := Run([]string{"brief", "--auto", "--agent", "kiro", "--task", "Read theme.ini"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(draft, "size=9") {
		t.Fatal(draft)
	}
}

func TestKiroSkipLinkedSettings(t *testing.T) {
	tempProject(t)
	outside := t.TempDir()
	if err := os.Symlink(outside, ".kiro"); err != nil {
		t.Skip(err)
	}
	for _, args := range [][]string{{"init", "--mcp", "--agent", "kiro", "--yes"}, {"rules", "--agent", "kiro", "--yes"}} {
		if err := Run(args); err == nil {
			t.Fatal(args)
		}
	}
	files, err := os.ReadDir(outside)
	if err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestKiroReaderExport(t *testing.T) {
	tempProject(t)
	args := []string{"config", "kiro", "--reader"}
	out := captureOutput(t, func() {
		if err := Run(args); err != nil {
			t.Fatal(err)
		}
	})
	var a struct {
		Name, Prompt                  string
		Tools, Resources              []string
		MCPServers                    map[string]any
		IncludeMcpJSON, IncludePowers *bool
	}
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	if a.Name != "tokensaver-reader" || !strings.Contains(a.Prompt, "UNRESOLVED") || a.Tools == nil || len(a.Tools) != 0 || a.Resources == nil || len(a.Resources) != 0 || a.MCPServers == nil || len(a.MCPServers) != 0 || a.IncludeMcpJSON == nil || *a.IncludeMcpJSON || a.IncludePowers == nil || *a.IncludePowers {
		t.Fatal(out)
	}
	if entries, err := os.ReadDir("."); err != nil || len(entries) != 0 {
		t.Fatal("reader export should not create files", entries, err)
	}
	for _, flag := range []string{"--tray", "--stdio", "--batch-only", "extra"} {
		if Run(append(args, flag)) == nil {
			t.Fatal("incompatible reader option", flag)
		}
	}
	file := append(args, "--output", "tokensaver-reader.json")
	if err := Run(file); err != nil {
		t.Fatal(err)
	}
	if err := Run(file); err == nil {
		t.Fatal("replaced existing file")
	}
}
