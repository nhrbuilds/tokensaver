package run

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// printingTool puts a fake tool on PATH that prints output and exits code.
func printingTool(t *testing.T, name, output string, code int) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\ncat <<'OUT'\n" + output + "\nOUT\nexit " + strconv.Itoa(code) + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// Requirement 2.3: a report with zero findings prints as "no problems", a
// failed run never reads that way, and other output passes through.
func TestCleanLinterReports(t *testing.T) {
	needShell(t)
	for _, c := range []struct {
		tool, sub, output, label, outside string
	}{
		{"ruff", "check", "[]", "ruff", "warning: b.py skipped"},
		{"shellcheck", "a.sh", "[]", "shellcheck", ""},
		{"golangci-lint", "run", `{"Issues":[],"Report":{"Linters":[{"Name":"errcheck","Enabled":true}]}}`, "golangci-lint", "0 issues."},
		{"biome", "check", `{"summary":{"errors":0,"warnings":0,"infos":0},"diagnostics":[],"command":"check"}`, "biome", "The json reporter is experimental."},
		{"terraform", "validate", "{\n  \"format_version\": \"1.0\",\n  \"valid\": true,\n  \"error_count\": 0,\n  \"warning_count\": 0,\n  \"diagnostics\": []\n}", "terraform validate", ""},
	} {
		t.Run(c.tool, func(t *testing.T) {
			do := func(output string, code int) string {
				printingTool(t, c.tool, output, code)
				o, out, _ := testOptions(t)
				if _, err := Command(context.Background(), []string{c.tool, c.sub}, o); err != nil {
					t.Fatal(err)
				}
				return out.String()
			}
			full := strings.TrimPrefix(c.output+"\n"+c.outside, "\n")
			if c.output == "" {
				full = ""
			}
			got := do(full, 0)
			if !strings.HasPrefix(got, c.label+": no problems\n") || !strings.Contains(got, c.outside) ||
				strings.Contains(got, "{") || strings.Contains(got, "[]") {
				t.Fatalf("clean run:\n%q", got)
			}
			if got, want := do(full, 2), full+"\ntokensaver: exit 2\n"; got != want {
				t.Fatalf("failed run: got %q want %q", got, want)
			}
			for _, other := range []string{"config loaded: {} plugins: [] done", `{"status":"ok"}`, `[{"name":"x"}]`, "[\n"} {
				if got := do(other, 0); got != other+"\n" {
					t.Fatalf("unrelated output changed: got %q want %q", got, other+"\n")
				}
			}
		})
	}
}
