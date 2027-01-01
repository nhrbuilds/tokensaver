package run

import (
	"context"
	"os"
	"os/exec"
	"testing"
)

// Requirement 2.10: eslint and mypy run as written, so a small run never
// prints more than the plain command.
func TestSmallLintRunNeverGrows(t *testing.T) {
	needShell(t)
	for _, c := range []struct {
		tool  string
		args  []string
		files map[string]string
	}{
		{"eslint", []string{"a.js"}, map[string]string{
			"eslint.config.mjs": `export default [{rules:{"no-unused-vars":"error","no-undef":"error"}}];`,
			"a.js":              "var x = 1;\nfoo();\n",
		}},
		{"mypy", []string{"t.py"}, map[string]string{"t.py": "x: int = \"s\"\n"}},
	} {
		t.Run(c.tool, func(t *testing.T) {
			if _, err := exec.LookPath(c.tool); err != nil {
				t.Skip(c.tool + " is not installed")
			}
			dir := t.TempDir()
			wd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Chdir(dir); err != nil {
				t.Fatal(err)
			}
			defer os.Chdir(wd)
			for name, body := range c.files {
				if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			plain, _ := exec.Command(c.tool, c.args...).CombinedOutput()
			o, out, _ := testOptions(t)
			if _, err := Command(context.Background(), append([]string{c.tool}, c.args...), o); err != nil {
				t.Fatal(err)
			}
			if out.String() != string(plain) {
				t.Fatalf("plain %d bytes, printed %d:\n%s", len(plain), out.Len(), out.String())
			}
		})
	}
}
