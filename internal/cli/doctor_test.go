package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindHook(t *testing.T) {
	tempProject(t)
	path := filepath.Join(".claude", "settings.json")
	if err := os.MkdirAll(".claude", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/x/tokensaver hook claude"}]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if found, p := findHook(path); !found || p != path {
		t.Fatalf("findHook = %v %q", found, p)
	}
	if err := os.WriteFile(path, []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/bin/other"}]}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if found, _ := findHook(path); found {
		t.Fatal("foreign hook reported as ours")
	}
	// Invalid JSON is reported as absent, never a crash.
	if err := os.WriteFile(path, []byte("{nope"), 0600); err != nil {
		t.Fatal(err)
	}
	if found, _ := findHook(path); found {
		t.Fatal("broken file reported as ours")
	}
}

func TestHasJSONServer(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("opencode.json", []byte(`{"mcp":{"tokensaver":{"type":"local"}},"other":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if !hasJSONServer("opencode.json", "mcp") {
		t.Fatal("expected tokensaver in mcp map")
	}
	if hasJSONServer("opencode.json", "mcpServers") {
		t.Fatal("wrong key answered true")
	}
	if err := os.WriteFile(".mcp.json", []byte(`{"mcpServers":{"other":{"command":"x"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if hasJSONServer(".mcp.json", "mcpServers") {
		t.Fatal("foreign server reported as tokensaver")
	}
}

func TestSameFile(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a")
	b := filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(a, b); err != nil {
		t.Skip("symlinks unavailable")
	}
	if !sameFile(a, b) {
		t.Fatal("symlink to the same file reported different")
	}
	if sameFile(a, filepath.Join(dir, "missing")) {
		t.Fatal("missing file reported same")
	}
}
