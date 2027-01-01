package hooks

import (
	"os"
	"path/filepath"
	"testing"
)

// Requirement 2.4: "*" anywhere in a rule matches the command, so it is left
// as typed.
func TestBashRuleWildcards(t *testing.T) {
	for _, c := range []struct {
		rule, command string
		want          bool
	}{
		{"Bash(* --no-verify)", "git commit -m x --no-verify", true},
		{"Bash(git log * --all)", "git log --oneline --all", true},
		{"Bash(git -C * push)", "git -C /repo push", true},
		// A match on a prefix at a word boundary counts too.
		{"Bash(git -C * push)", "git -C /repo push origin main", true},
		{"Bash(* --no-verify)", "git commit --no-verify-signatures", false},
		{"Bash(git log * --all)", "git status --all", false},
		{"Bash(git -C * push)", "git -C /repo pull", false},
	} {
		if got := bashRuleMatches(c.rule, c.command); got != c.want {
			t.Errorf("%q vs %q: got %v, want %v", c.rule, c.command, got, c.want)
		}
	}
}

func TestBashRuleForms(t *testing.T) {
	for _, c := range []struct {
		rule, command string
		want          bool
	}{
		{"Bash", "git status", true},
		{"Bash(*)", "git status", true},
		{"Read(*)", "git status", false},
		{"Bash(ls:*)", "ls", true},
		{"Bash(ls *)", "ls", true},
		{"Bash(ls *)", "lsof", false},
		{"Bash(ls*)", "lsof", true},
		// Everything but "*" is literal.
		{"Bash(rm a.c)", "rm abc", false},
		{"Bash(git:* push)", "git status push", false},
		{"Bash(* --force)", "git commit -m 'a\nb' --force", true},
	} {
		if got := bashRuleMatches(c.rule, c.command); got != c.want {
			t.Errorf("%q vs %q: got %v, want %v", c.rule, c.command, got, c.want)
		}
	}
}

// Rules from the project root, a parent directory's local file, a linked
// worktree's main checkout and managed settings apply from a subdirectory.
func TestClaudeDeniesSettingsLocations(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rule := func(path, command string) {
		write(path, `{"permissions":{"ask":["Bash(`+command+`)"]}}`)
	}
	rule("project/.claude/settings.json", "make project")
	rule(".claude/settings.local.json", "make parent")
	rule("main/.claude/settings.local.json", "make worktree")
	rule("managed/managed-settings.json", "make managed")
	rule("managed/managed-settings.d/10-a.json", "make dropin")
	write("tree/.git", "gitdir: "+filepath.Join(root, "main", ".git", "worktrees", "tree"))
	write("tree/sub/x", "")
	write("project/sub/x", "")

	old := managedDirs
	managedDirs = []string{filepath.Join(root, "managed")}
	t.Cleanup(func() { managedDirs = old })
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")

	check := func(dir string, commands ...string) {
		t.Helper()
		t.Chdir(filepath.Join(root, dir))
		for _, c := range commands {
			if !ClaudeDenies(c) {
				t.Errorf("from %s: %q not covered", dir, c)
			}
		}
	}
	check("project/sub", "make project", "make parent", "make managed", "make dropin")
	check("tree/sub", "make worktree")
	t.Setenv("CLAUDE_PROJECT_DIR", filepath.Join(root, "project"))
	check("tree", "make project")
}
