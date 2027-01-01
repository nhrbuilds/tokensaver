package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditRulesAddsBlock(t *testing.T) {
	got, changed := editRules("# My project\n\nSome intro.\n", false)
	if !changed {
		t.Fatal("adding to a document reported no change")
	}
	if !strings.Contains(got, rulesMarkerStart) || !strings.Contains(got, rulesMarkerEnd) {
		t.Fatalf("markers missing:\n%s", got)
	}
	if !strings.HasPrefix(got, "# My project\n\nSome intro.\n\n") {
		t.Fatalf("existing content damaged:\n%s", got)
	}
	if strings.Count(got, rulesMarkerStart) != 1 {
		t.Fatalf("block duplicated:\n%s", got)
	}
}

func TestEditRulesCreatesFile(t *testing.T) {
	got, changed := editRules("", false)
	if !changed || !strings.Contains(got, rulesText) {
		t.Fatalf("empty document not initialised: %q", got)
	}
	if !strings.HasPrefix(got, rulesMarkerStart) {
		t.Fatalf("empty document should start with the marker: %q", got)
	}
}

func TestEditRulesIdempotent(t *testing.T) {
	once, _ := editRules("intro\n", false)
	twice, changed := editRules(once, false)
	if changed {
		t.Fatalf("second install changed the document:\n%s", twice)
	}
	if twice != once {
		t.Fatal("second install produced different content")
	}
}

func TestEditRulesReplacesStaleBlock(t *testing.T) {
	stale := rulesMarkerStart + "\nold text\n" + rulesMarkerEnd + "\n"
	got, changed := editRules("before\n\n"+stale+"after\n", false)
	if !changed {
		t.Fatal("stale block not replaced")
	}
	if strings.Contains(got, "old text") {
		t.Fatalf("stale text survived:\n%s", got)
	}
	if !strings.Contains(got, "before\n") || !strings.Contains(got, "after\n") {
		t.Fatalf("surrounding text damaged:\n%s", got)
	}
	if !strings.Contains(got, rulesText) {
		t.Fatal("current text missing")
	}
}

func TestEditRulesUninstall(t *testing.T) {
	withBlock, _ := editRules("# Title\n\nbody\n", false)
	got, changed := editRules(withBlock, true)
	if !changed {
		t.Fatal("uninstall reported no change")
	}
	if strings.Contains(got, "tokensaver") || strings.Contains(got, rulesMarkerStart) {
		t.Fatalf("block survived uninstall:\n%s", got)
	}
	if !strings.Contains(got, "# Title") || !strings.Contains(got, "body") {
		t.Fatalf("original content damaged:\n%s", got)
	}
	// Idempotent.
	if _, changed := editRules(got, true); changed {
		t.Fatal("second uninstall changed the document")
	}
	// Uninstall without a block is a no-op.
	if _, changed := editRules("# plain\n", true); changed {
		t.Fatal("uninstall touched a document without a block")
	}
}

func TestRulesCommandWritesAndUninstalls(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(prev) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := rulesCommand([]string{"--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "tokensaver run") {
		t.Fatalf("rules text missing:\n%s", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md.bak")); !os.IsNotExist(err) {
		t.Log("backup created on first write (acceptable)")
	}
	// Idempotent second run.
	if err := rulesCommand([]string{"--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), rulesMarkerStart) != 1 {
		t.Fatalf("block duplicated:\n%s", data)
	}
	// Uninstall.
	if err := rulesCommand([]string{"--yes", "--uninstall"}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(dir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "tokensaver") {
		t.Fatalf("block survived uninstall:\n%s", data)
	}
}

func TestRulesCommandAgentFiles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	dir := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(prev) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	if err := rulesCommand([]string{"--yes", "--agent", "claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err != nil {
		t.Fatalf("CLAUDE.md not written: %v", err)
	}
	if err := rulesCommand([]string{"--yes", "--file", "custom-rules.md"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "custom-rules.md")); err != nil {
		t.Fatalf("custom file not written: %v", err)
	}
	if err := rulesCommand([]string{"--yes", "--agent", "nope"}); err == nil {
		t.Fatal("unknown agent accepted")
	}
}
