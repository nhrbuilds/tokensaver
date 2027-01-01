package rewrite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/hooks"
)

func opt() Options { return Options{Prefix: Prefix} }

func TestExcludeList(t *testing.T) {
	o := opt()
	o.Exclude = []string{"git push", "^docker (build|compose)"}
	for _, c := range []struct {
		in   string
		want string
	}{
		{"git push origin main", ""},
		{"git push", ""},
		{"git status", Prefix + "git status"},
		{"docker build .", ""},
		{"git status && git push origin", Prefix + "git status && git push origin"},
	} {
		got, ok := CommandWith(reg, c.in, o)
		if c.want == "" {
			if ok {
				t.Errorf("%q: expected no rewrite, got %q", c.in, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("%q: got %q (ok=%v), want %q", c.in, got, ok, c.want)
		}
	}
}

// A mutating command runs as typed when the agent's permission rules cannot
// be read; a read-only command of the same tool is still wrapped.
func TestNoMutating(t *testing.T) {
	o := opt()
	o.NoMutating = true
	if got, ok := CommandWith(reg, "git push origin main", o); ok {
		t.Fatalf("git push must not be rewritten: %q", got)
	}
	if got, ok := CommandWith(reg, "git -C /repo push origin main", o); ok {
		t.Fatalf("git -C … push must not be rewritten: %q", got)
	}
	got, ok := CommandWith(reg, "git status", o)
	if !ok || got != Prefix+"git status" {
		t.Fatalf("git status should be rewritten, got %q", got)
	}
}

// When the agent's permission rules deny or ask about a command, the rewrite
// must not hide it from them.
func TestDenyCheck(t *testing.T) {
	o := opt()
	o.DenyCheck = func(command string) bool { return strings.HasPrefix(command, "git push") }
	if got, ok := CommandWith(reg, "git push origin", o); ok {
		t.Fatalf("a denied command must not be rewritten: %q", got)
	}
	got, ok := CommandWith(reg, "git status", o)
	if !ok || got != Prefix+"git status" {
		t.Fatalf("git status should be rewritten, got %q", got)
	}
}

// DefaultOptions always yields a usable prefix: the bare command when
// tokensaver resolves on PATH, otherwise an absolute binary path.
func TestDefaultOptionsHasPrefix(t *testing.T) {
	o := DefaultOptions()
	if o.Prefix == "" {
		t.Fatal("empty prefix")
	}
	if !strings.HasSuffix(o.Prefix, "run ") {
		t.Fatalf("prefix %q must end in a run subcommand", o.Prefix)
	}
}

// A rule written against the command as typed, with its assignments, wrappers
// and quotes, keeps it unrewritten.
func TestDenyRulesAsWritten(t *testing.T) {
	for _, c := range []struct{ rule, in string }{
		{"Bash(timeout * make deploy)", "timeout 30 make deploy"},
		{"Bash(timeout * make deploy)", "FOO=1 timeout 30 make deploy"},
		{"Bash(timeout * make deploy)", "cd x && timeout 30 make deploy"},
		{"Bash(make deploy)", "timeout 30 make deploy"},
		{"Bash(FOO=1 *)", "FOO=1 make deploy"},
		{"Bash(FOO=1 *)", `FOO="1" make deploy`},
		{"Bash(FOO=1 *)", "cd x && FOO=1 make deploy"},
		{"Bash(env BAR=2 *)", "env BAR=2 make deploy"},
		{`Bash(git log --grep "wip*)`, `git log --grep "wip now"`},
		{"Bash(git log --grep wip)", `git log --grep "wip"`},
		{"Bash(git -C * log)", "git  -C /repo   log -5"},
		{"Bash(* && make deploy)", "git status && make deploy"},
		{"Bash", "git status"},
		{"Bash(*)", "git status && make deploy"},
	} {
		t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
		path := filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json")
		data, _ := json.Marshal(map[string]any{"permissions": map[string]any{"deny": []string{c.rule}}})
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		o := opt()
		o.DenyCheck = hooks.ClaudeDenies
		if got, ok := CommandWith(reg, c.in, o); ok {
			t.Errorf("%q with %q: rewritten to %q", c.in, c.rule, got)
		}
		// Without the rule the same command is rewritten, so the case is real.
		if _, ok := CommandWith(reg, c.in, opt()); !ok {
			t.Errorf("%q: never rewritten, case proves nothing", c.in)
		}
	}
}
