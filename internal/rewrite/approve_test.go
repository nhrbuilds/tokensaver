package rewrite

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mvdan.cc/sh/v3/syntax"
)

func allowed(t *testing.T, command string) bool {
	t.Helper()
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		t.Fatal(err)
	}
	in, ok := newScope("", "")
	return ok && readOnly(file.Stmts, in)
}

func checkAllowed(t *testing.T, want bool, commands ...string) {
	t.Helper()
	for _, c := range commands {
		if allowed(t, c) != want {
			t.Errorf("approved=%t for %q", !want, c)
		}
	}
}

func TestGitOperandScope(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := scope{dir: root, root: root}
	for _, arg := range []string{"HEAD", "HEAD:src/a.go", "src/a.go", filepath.Join(root, "src", "a.go")} {
		if !s.gitOperand(arg) {
			t.Errorf("rejected local operand %q", arg)
		}
	}
	outside := []string{"/dev/null", "../file", "src/../file", "HEAD:.env"}
	if filepath.Separator == '\\' {
		outside = append(outside, `\dev\null`, `..\file`, `src\..\file`, `C:file`)
	}
	for _, arg := range outside {
		if s.gitOperand(arg) {
			t.Errorf("unexpectedly approved %q", arg)
		}
	}
}

func TestReadOnlyStaysInWorkspaceAndOffSecrets(t *testing.T) {
	home, work := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Chdir(work)
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "outside", "f"))
	write("src/a.go")
	if err := os.Symlink(filepath.Join(home, "outside"), "out"); err != nil {
		t.Fatal(err)
	}
	checkAllowed(t, true, "cat src/a.go", "head -n 5 src/a.go", "tail -20 src/a.go", "ls -la src", "grep -rn x src",
		"grep -e x -A 3 src/a.go", "cat "+filepath.ToSlash(filepath.Join(work, "src/a.go")), "wc -l src/a.go", "du -sh src",
		`find src -name "*.go"`, "tree src", "pwd", "df -h")
	checkAllowed(t, false,
		"cat /etc/passwd", "cat ../x", "cat src/../../x", "cat out/f", "ls "+home, "ls ..", "ls -RL .",
		"grep -r . "+filepath.Join(home, ".ssh"), "grep -r x .", "grep -R x src", "grep -f /etc/passwd x src/a.go",
		"find / -name id_rsa", "find -L . -name f", "du -a /home", "du -L .", "tree /", "tree -l", "head -n 5 out/f",
		"wc --files0-from=list", "cat .env", "cat src/.env.local", "cat id_rsa", "grep x key.pem",
		"git diff --no-index /dev/null src/a.go", "git diff --no-inde a b", "git diff /dev/null src/a.go",
		"git diff ../a ../b", "git show HEAD:.env", "git diff -- .env")
	write(".env")
	checkAllowed(t, false, "grep -r KEY .")

	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	// A tracked secret file shows up in diffs without being named.
	git("init", "-q")
	checkAllowed(t, true, "git status", "git diff", "git log", "git show")
	git("add", ".env")
	checkAllowed(t, false, "git diff", "git log -p", "git show")
	// A repository above the workspace holds files outside it.
	t.Chdir("src")
	checkAllowed(t, false, "git diff", "git status")
}
