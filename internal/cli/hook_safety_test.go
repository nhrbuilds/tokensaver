package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"tokensaver/internal/filters"
	"tokensaver/internal/hooks"
	"tokensaver/internal/rewrite"
)

func hookRewrites(agent, command string) bool {
	_, ok := rewrite.CommandWith(filters.BuiltinRegistry(), command, rewriteOptionsFor(agent))
	return ok
}

// isolateHome keeps the user's real agent settings out of the test and
// returns a fresh working directory.
func isolateHome(t *testing.T) (home, work string) {
	t.Helper()
	home, work = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv("TOKENSAVER_HOOK_MUTATING", "")
	t.Chdir(work)
	return home, work
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHookLeavesPathChangingCommands(t *testing.T) {
	isolateHome(t)
	for _, command := range []string{
		"env -i make",
		"env - make",
		"env --ignore-environment make",
		"env PATH=/usr/bin make",
		`env "PATH=$HOME/bin" make`,
		"env -u PATH make",
		"env --unset=PATH make",
		"timeout 5 env -i make",
		"PATH=/usr/bin go test ./...",
		"PATH+=:/x make",
		"export PATH=/x; make",
		`export "PATH=/x" && make`,
		"declare -x PATH=/x; make",
		"unset PATH; make",
		"PATH=/x; make",
		"(export PATH=/x); make",
	} {
		for _, agent := range []string{"claude", "gemini"} {
			if hookRewrites(agent, command) {
				t.Errorf("%s: rewrote %q", agent, command)
			}
		}
	}
	for _, command := range []string{"make", "env FOO=1 make", "export GOFLAGS=-v; make", "export PATH; make"} {
		if !hookRewrites("claude", command) {
			t.Errorf("did not rewrite %q", command)
		}
	}
}

// Cursor and Codex apply a rewrite only with an "allow" reply, which covers
// the whole command line.
func TestAllowReplyOnlyForReadOnlyCommands(t *testing.T) {
	isolateHome(t)
	t.Setenv("TOKENSAVER_HOOK_MUTATING", "on")
	for _, command := range []string{
		"find . -name x -delete",
		"find . -exec rm -rf {} +",
		"find . -fprint out",
		"make deploy",
		"npm install evil-pkg",
		"docker build --push .",
		"go test ./...",
		"git push",
		"git status && rm -rf build",
		"rm -rf build; git status",
		"git status | sh",
		"git status > out",
		"git status &",
		"git status $(rm x)",
		"git log $FLAGS",
		"git diff --output=x",
		"git diff --outp=x",
		"git diff --ext-diff",
		"git -c core.pager=x log",
		"GIT_EXTERNAL_DIFF=x git diff",
		"env git status",
		"./ls -R",
		"tree -o out",
		`grep -r x . "$(rm y)"`,
		"find . *",
	} {
		for _, agent := range []string{"cursor", "codex"} {
			if hookRewrites(agent, command) {
				t.Errorf("%s: approved %q", agent, command)
			}
		}
	}
	for _, command := range []string{"git status", "git log --oneline -20", `find . -name "*.go"`, "grep -rn TODO .", "git status && git diff --stat"} {
		for _, agent := range []string{"cursor", "codex"} {
			if !hookRewrites(agent, command) {
				t.Errorf("%s: did not rewrite read-only %q", agent, command)
			}
		}
	}
}

func TestCodexDecisionSitsInHookSpecificOutput(t *testing.T) {
	got := string(hooks.Output("codex", "tokensaver run git status", map[string]any{"command": "git status"}))
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow","updatedInput":{"command":"tokensaver run git status"}}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestClaudeReadRulesStopRewrites(t *testing.T) {
	for _, list := range []string{"deny", "ask"} {
		home, work := isolateHome(t)
		writeTestFile(t, filepath.Join(home, ".claude", "settings.json"),
			`{"permissions":{"`+list+`":["Read(./.env)","Read(./secrets/**)","Read(~/.ssh/**)"]}}`)
		writeTestFile(t, filepath.Join(work, ".env"), "KEY=1\n")
		writeTestFile(t, filepath.Join(work, "secrets", "key.txt"), "k\n")
		writeTestFile(t, filepath.Join(work, "app.log"), "x\n")
		if err := os.Symlink(".env", filepath.Join(work, "link")); err != nil {
			t.Fatal(err)
		}
		for _, command := range []string{
			"grep -r KEY .env",
			"grep KEY .env",
			"grep KEY " + filepath.Join(work, ".env"),
			"grep KEY link",
			"grep KEY secrets/key.txt",
			"grep -r KEY .",
			"grep -rn KEY",
			"grep KEY *",
			"grep KEY .e*",
			"grep KEY $FILE",
			"grep -f .env app.log",
			"grep -e KEY .env app.log",
			"grep KEY missing",
			"ls",
			"ls -la secrets",
			"find . -name '*.go'",
			"tree",
			"du -sh .",
			"cd secrets && grep k key.txt",
			"git diff",
			"git show HEAD",
			"git log -p",
			"shellcheck .env",
			"make < .env",
			"make && cat .env",
		} {
			if hookRewrites("claude", command) {
				t.Errorf("%s: rewrote %q", list, command)
			}
		}
		for _, command := range []string{"make", "go test ./...", "git status", "grep -n x app.log"} {
			if !hookRewrites("claude", command) {
				t.Errorf("%s: did not rewrite %q", list, command)
			}
		}
	}
}

func TestClaudeWithoutReadRulesStillRewritesReaders(t *testing.T) {
	isolateHome(t)
	for _, command := range []string{"grep -r KEY .", "find . -name x", "git diff"} {
		if !hookRewrites("claude", command) {
			t.Errorf("did not rewrite %q", command)
		}
	}
}

// init repairs a hook whose absolute executable has moved and keeps the
// sibling hook and the extra field.
func TestInitRepairsStaleHookPath(t *testing.T) {
	home, _ := isolateHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	missing := filepath.Join(home, "gone", "tokensaver")
	data, err := json.Marshal(map[string]any{"hooks": map[string]any{"PreToolUse": []any{
		map[string]any{"matcher": "Bash", "hooks": []any{
			map[string]any{"type": "command", "command": "/usr/bin/some-linter"},
			map[string]any{"type": "command", "command": `"` + missing + `" hook claude`, "timeout": 5},
		}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, path, string(data))
	captureOutput(t, func() {
		if err := initCommand([]string{"--agent", "claude", "--yes"}); err != nil {
			t.Fatal(err)
		}
	})
	exe, err := executablePath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Hooks struct {
			PreToolUse []struct {
				Hooks []map[string]any
			}
		}
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	pre := got.Hooks.PreToolUse
	if len(pre) != 1 || len(pre[0].Hooks) != 2 {
		t.Fatalf("unexpected settings: %s", raw)
	}
	if pre[0].Hooks[0]["command"] != "/usr/bin/some-linter" ||
		pre[0].Hooks[1]["command"] != `"`+exe+`" hook claude` ||
		pre[0].Hooks[1]["timeout"] != float64(5) {
		t.Fatalf("stale hook not repaired in place: %s", raw)
	}
}

// A hook wrapper must call this binary: an older tokensaver earlier on PATH
// cannot parse the hook marker. Test binaries keep the bare prefix.
func TestHookPrefixPrefersOwnBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PATH lookup needs an .exe name")
	}
	isolateHome(t)
	makeExe := func(dir string) string {
		p := filepath.Join(dir, "tokensaver")
		writeTestFile(t, p, "#!/bin/sh\n")
		if err := os.Chmod(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	own := makeExe(t.TempDir())
	other := makeExe(t.TempDir())
	bare := "tokensaver run --hook-agent=claude -- "
	t.Setenv("PATH", filepath.Dir(other))
	if got := rewriteOptionsFor("claude").Prefix; got != bare {
		t.Fatalf("test binary prefix = %q, want %q", got, bare)
	}
	previous := ownExecutable
	t.Cleanup(func() { ownExecutable = previous })
	ownExecutable = func() (string, error) { return own, nil }
	if got, want := rewriteOptionsFor("claude").Prefix, `"`+own+`" run --hook-agent=claude -- `; got != want {
		t.Fatalf("prefix = %q, want %q", got, want)
	}
	t.Setenv("PATH", filepath.Dir(own))
	if got := rewriteOptionsFor("claude").Prefix; got != bare {
		t.Fatalf("same binary on PATH: prefix = %q, want %q", got, bare)
	}
	odd := makeExe(filepath.Join(t.TempDir(), "a$b"))
	ownExecutable = func() (string, error) { return odd, nil }
	t.Setenv("PATH", filepath.Dir(other))
	if got := rewriteOptionsFor("claude").Prefix; got != bare {
		t.Fatalf("unsafe path was interpolated: %q", got)
	}
}
