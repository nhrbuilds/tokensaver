package cli

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
)

func patchCLI(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "reply-")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old }()
	output := captureOutput(t, func() { err = Run(append([]string{"patch"}, args...)) })
	return output, err
}

func TestPatchFlow(t *testing.T) {
	tempProject(t)
	content := "package app\nfunc taskCost() int {\n\treturn 5\n}\n" + strings.Repeat("// unrelated\n", 100)
	for path, value := range map[string]string{"main.go": content, "spec.txt": "maximum 6\n"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	full, err := patchCLI(t, "", "prompt", "--task", "Change cost", "main.go")
	if err != nil || !strings.Contains(full, "appear in full") || !strings.Contains(full, "unrelated") {
		t.Fatalf("full prompt: %.120s %v", full, err)
	}
	prompt, err := patchCLI(t, "", "prompt", "--task", "Set cost to maximum", "--context", "spec.txt", "--focus", "taskCost", "main.go")
	base := regexp.MustCompile(`\["([0-9a-f]{20})",`).FindStringSubmatch(prompt)
	if err != nil || len(base) != 2 || !strings.Contains(prompt, "maximum 6") || !strings.Contains(prompt, "return 5") || strings.Contains(prompt, "unrelated") || strings.Contains(prompt, "appear in full") {
		t.Fatalf("prompt %s: %v", prompt, err)
	}
	reply := fmt.Sprintf(`["%s",[1,["\treturn 5"],["\treturn 6"]]]`, base[1])
	args := []string{"diff", "--context", "spec.txt", "main.go"}
	diff, err := patchCLI(t, reply, args...)
	if err != nil || !strings.Contains(diff, "-\treturn 5\n+\treturn 6\n") || strings.Contains(diff, "spec.txt") {
		t.Fatal(diff, err)
	}
	body, err := os.ReadFile("main.go")
	if err != nil || string(body) != content {
		t.Fatal("modified target")
	}
	for _, bad := range []string{strings.Replace(reply, "[1,", "[2,", 1), "[]", reply + " extra", strings.Repeat("x", 262145)} {
		if got, err := patchCLI(t, bad, args...); err == nil || got != "" {
			t.Fatalf("unexpected patch %q %v", got, err)
		}
	}
	if err := os.WriteFile("spec.txt", []byte("maximum 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := patchCLI(t, reply, args...); err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestPatchRestrictions(t *testing.T) {
	tempProject(t)
	for path, value := range map[string]string{"safe.py": "x = 1\n", "private.txt": "password=test-credential-check\n", ".hidden": "hidden", "empty": "", "mixed.txt": "a\r\nb\n"} {
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink("safe.py", "link.py")
	for _, args := range [][]string{
		{"private.txt"}, {"link.py"}, {"--context", "private.txt", "safe.py"}, {"--context", "safe.py", "safe.py"},
		{"empty"}, {"mixed.txt"}, {"safe.py", "./safe.py"}, {"../safe.py"}, {".hidden"}, {"--max-lines", "1", "safe.py"}, {"--focus", "bad path", "safe.py"},
	} {
		out, err := patchCLI(t, "", append([]string{"prompt", "--task", "Edit"}, args...)...)
		if err == nil || out != "" {
			t.Fatal(args, out, err)
		}
	}
}
