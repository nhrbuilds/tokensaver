package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A project-only setup must be visible without claiming user-wide setup.
func TestProjectSetupsReportsOnlyFolderSettings(t *testing.T) {
	root := agentProject(t)
	app := new(App)
	if err := os.WriteFile(filepath.Join(root, ".mcp.json"), []byte(`{"mcpServers":{"tokensaver":{"command":"tokensaver","args":["serve"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(root), "other")
	gone := filepath.Join(filepath.Dir(root), "gone")
	for _, dir := range []string{other, gone} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	os.Remove(gone)
	got := app.ProjectSetups([]string{root, other, root, gone, "relative"})
	if len(got) != 4 {
		t.Fatalf("setups = %+v", got)
	}
	if !slices.Equal(got[0].Agents, []string{"claude", "minimax-code"}) || got[0].Missing || got[0].Name != filepath.Base(root) {
		t.Fatalf("project = %+v", got[0])
	}
	if len(got[1].Agents) != 0 || got[1].Missing {
		t.Fatalf("other folder inherited setup: %+v", got[1])
	}
	if !got[2].Missing || !got[3].Missing {
		t.Fatalf("missing folders = %+v", got[2:])
	}
	// User-wide detection still reports Claude Code as not configured.
	if findAgent(t, "", "claude").Configured {
		t.Fatal("project entry reported as user-wide")
	}
	// The folder view reports it with project scope.
	if a := findAgent(t, root, "claude"); !a.Configured || a.Scope != "project" {
		t.Fatalf("folder view = %+v", a)
	}
}
