package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func creationBase(t *testing.T, args ...string) string {
	t.Helper()
	prompt, err := patchCLI(t, "", append([]string{"prompt", "--task", "add tests"}, args...)...)
	m := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(prompt)
	if err != nil || len(m) != 2 || !strings.Contains(prompt, "(new file)") {
		t.Fatal(err, prompt)
	}
	return m[1]
}

func TestPatchCreateMixed(t *testing.T) {
	tempProject(t)
	for path, text := range map[string]string{"src.py": "value = 0\r\n", "spec.md": "set to one\n"} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"--create", "tests/value.py", "--create", "notes.txt", "--context", "spec.md", "src.py"}
	base := creationBase(t, args...)
	reply := fmt.Sprintf(`["%s",[3,[],["--- a/literal","+++ b/literal","Ω"]],[1,["value = 0"],["value = 1"]],[2,[],["from src import value","","assert value == 1"]]]`, base)
	diff, err := patchCLI(t, reply, append([]string{"diff"}, args...)...)
	if err != nil || !strings.Contains(diff, "--- /dev/null\n+++ b/tests/value.py\n@@ -0,0 +1,3 @@\n") {
		t.Fatal(diff, err)
	}
	for _, path := range []string{"tests", "notes.txt"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("unexpected write", path, err)
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	cmd := exec.Command("git", "apply", "--whitespace=nowarn", "-")
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	cmd.Stdin = strings.NewReader(diff)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply: %s %v\n%s", output, err, diff)
	}
	for path, want := range map[string]string{"tests/value.py": "from src import value\n\nassert value == 1\n", "src.py": "value = 1\r\n", "notes.txt": "--- a/literal\n+++ b/literal\nΩ\n", "spec.md": "set to one\n"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
}

func TestPatchCreateScope(t *testing.T) {
	tempProject(t)
	args := []string{"--create", "new.txt"}
	reply := fmt.Sprintf(`["%s",[1,[],["test"]]]`, creationBase(t, args...))
	if got, err := patchCLI(t, reply, "diff", "--create", "new.txt"); err != nil || !strings.Contains(got, "+test\n") {
		t.Fatal(got, err)
	}
	for _, changed := range []string{"other.txt", "new.txt"} {
		if changed == "new.txt" {
			if err := os.WriteFile(changed, nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := patchCLI(t, reply, "diff", "--create", changed); err == nil || got != "" {
			t.Fatal(got, err)
		}
	}
	for _, bad := range [][]string{
		{"--create", "new.txt"}, {"--create", "new.txt/x"}, {"--create", "../x"}, {"--create", "x/.git/y"}, {"--create", "/file"}, {"--create", "dir/../new"},
		{"--create", "dir/a", "--create", "dir/A"}, {"--create", "dir/a", "--create", "dir"}, {"--create", "dir", "--create", "dir/b"},
		{"--create", "x", "--numbered"}, {"--create", "x", "--match", "text"}, {"--create", "x", "--focus", "absent"},
		{"--create", "x", "--max-lines", "1"}, {"--create", "x", "--context", "new.txt", "--create", "NEW.txt"},
	} {
		if got, err := patchCLI(t, "", append([]string{"prompt", "--task", "test"}, bad...)...); err == nil || got != "" {
			t.Fatal(bad, got, err)
		}
	}
	if err := os.Symlink(t.TempDir(), "link"); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink("missing", "dangling"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link", filepath.Join("link", "file"), "dangling"} {
		if got, err := patchCLI(t, "", "prompt", "--task", "test", "--create", name); err == nil || got != "" {
			t.Fatal(name, got, err)
		}
	}
}

func TestPatchCreateAtomic(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("context.txt", []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--create", "a", "--create", "b", "--context", "context.txt"}
	base := creationBase(t, args...)
	diff := append([]string{"diff"}, args...)
	for _, bad := range []string{
		`[2,[],[]]`, `[2,[],["  "]]`, `[2,["old"],["new"]]`, `[2,null,["new"]]`, `[2,[],["one\ntwo"]]`, `[2,[],["\ud800"]]`, `[2,[],["password=test-credential-check"]]`, `[3,[],["x"]]`, `[1,[],["y"]]`, `[2,[],["a"]],[2,[],["b"]]`,
	} {
		if got, err := patchCLI(t, fmt.Sprintf(`["%s",[1,[],["ok"]],%s]`, base, bad), diff...); err == nil || got != "" {
			t.Fatal(bad, got, err)
		}
	}
	if got, err := patchCLI(t, fmt.Sprintf(`["%s",[1,[],["ok"]]]`, base), diff...); err == nil || got != "" {
		t.Fatal(got, err)
	}
	if swapped := creationBase(t, "--create", "b", "--create", "a", "--context", "context.txt"); swapped == base {
		t.Fatal("new paths must bind in order")
	}
	if err := os.WriteFile("context.txt", []byte("second\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := patchCLI(t, fmt.Sprintf(`["%s",[1,[],["ok"]],[2,[],["test"]]]`, base), diff...); err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestPatchCreateWithFocusedContext(t *testing.T) {
	tempProject(t)
	body := "package app\nfunc Rate() int { return 5 }\n" + strings.Repeat("// unrelated content\n", 500)
	if err := os.WriteFile("main.go", []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := patchCLI(t, "", "prompt", "--task", "test Rate", "--context", "main.go", "--context-match", "Rate", "--create", "rate_test.go")
	if err != nil || strings.Contains(got, "unrelated") || !strings.Contains(got, "return 5") || !strings.Contains(got, `Target 1 "rate_test.go" (new file)`) {
		t.Fatal(err, got)
	}
	var args = []string{"prompt", "--task", "create"}
	for i := 0; i < 17; i++ {
		args = append(args, "--create", fmt.Sprint(i))
	}
	if out, err := patchCLI(t, "", args...); err == nil || out != "" {
		t.Fatal(out, err)
	}
}
