package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestLocalProfileBundle(t *testing.T) {
	dir := t.TempDir()
	for _, mode := range []string{"--stdio", "--auto"} {
		out := filepath.Join(dir, mode+".json")
		args := []string{"all", mode, "--name", "example", "--output", out}
		if mode == "--stdio" {
			args = append(args, "--root", dir)
		}
		if err := configCommand(args); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		var bundle map[string]json.RawMessage
		if err = json.Unmarshal(data, &bundle); err != nil {
			t.Fatal(err)
		}
		if len(bundle) != len(localAgents) {
			t.Fatalf("got %d profiles", len(bundle))
		}
		for _, id := range localAgents {
			raw := string(bundle[id])
			if destinations[id] == "" || !strings.Contains(raw, "example") || strings.Contains(raw, "Bearer ") {
				t.Fatalf("%s: %s", id, raw)
			}
			if mode == "--stdio" && (!strings.Contains(raw, "--root") || !strings.Contains(raw, "--no-cache")) {
				t.Fatalf("%s: missing project safeguards", id)
			}
			if mode == "--auto" && (!strings.Contains(raw, "--auto") || strings.Contains(raw, "--root")) {
				t.Fatalf("%s: wrong workspace mode", id)
			}
		}
	}
}

func TestLocalOnlyProfilesRejectHTTP(t *testing.T) {
	dir := t.TempDir()
	for _, id := range localAgents[len(agents):] {
		for _, extra := range [][]string{nil, {"--tray"}} {
			err := configCommand(append([]string{id, "--root", dir, "--output", filepath.Join(dir, id)}, extra...))
			if err == nil || !strings.Contains(err.Error(), "requires --stdio") {
				t.Fatalf("%s %v: %v", id, extra, err)
			}
		}
	}
}

// MiniMax Code reads project .mcp.json in the same layout as Claude Code.
func TestMiniMaxCodeProfileMatchesClaudeProject(t *testing.T) {
	dir := t.TempDir()
	read := func(id string) []byte {
		t.Helper()
		out := filepath.Join(dir, id+".json")
		if err := configCommand([]string{id, "--stdio", "--root", dir, "--output", out}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	claude, minimax := read("claude"), read("minimax-code")
	if string(claude) != string(minimax) {
		t.Fatalf("profiles differ:\n%s\n%s", claude, minimax)
	}
	var doc struct {
		Servers map[string]struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(minimax, &doc); err != nil {
		t.Fatal(err)
	}
	entry, ok := doc.Servers["tokensaver"]
	if len(doc.Servers) != 1 || !ok || entry.Type != "stdio" || entry.Command == "" ||
		len(entry.Args) < 4 || entry.Args[0] != "serve" || entry.Args[2] != dir || !strings.Contains(string(minimax), "--no-cache") {
		t.Fatalf("unexpected MiniMax Code profile: %s", minimax)
	}
	if err := configCommand([]string{"minimax-code", "--root", dir}); err == nil || !strings.Contains(err.Error(), "requires --stdio") {
		t.Fatalf("accepted an HTTP profile: %v", err)
	}
}

func TestVibeProfileTOML(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "vibe.toml")
	if err := configCommand([]string{"vibe", "--stdio", "--root", dir, "--output", out, "--name", "demo"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Servers []struct {
			Name      string   `toml:"name"`
			Args      []string `toml:"args"`
			Transport string   `toml:"transport"`
		} `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Servers) != 1 || cfg.Servers[0].Name != "demo" || cfg.Servers[0].Transport != "stdio" || len(cfg.Servers[0].Args) < 3 || cfg.Servers[0].Args[2] != dir {
		t.Fatalf("unexpected Vibe settings: %s", data)
	}
}
