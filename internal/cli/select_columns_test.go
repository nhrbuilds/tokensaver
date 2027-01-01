package cli

import (
	"os"
	"strings"
	"testing"
)

func TestSelectColumnsCLI(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	for _, path := range []string{"one.js", "two.js"} {
		if err := os.WriteFile(path, []byte(strings.Repeat(".", 12000)+"αxyzβ"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(flags ...string) (string, error) {
		var err error
		out := captureOutput(t, func() { err = Run(append(append([]string{"select"}, flags...), "one.js", "two.js")) })
		return out, err
	}
	out, err := run("--columns", "1", "-m", "xyz")
	if err != nil || strings.Count(out, "L1 B12001-12007/12007: αxyzβ\n") != 2 || !strings.Contains(out, "one.js") || !strings.Contains(out, "two.js") {
		t.Fatal(out, err)
	}
	for _, flags := range [][]string{
		{"-m", "xyz"}, {"--columns", "1"}, {"--columns", "0", "-m", "xyz"}, {"--columns", "1", "--columns", "2", "-m", "xyz"},
		{"--columns", "2", "-m", "xyz", "--max-lines", "3"}, {"--columns", "1", "-m", "xyz", "--scope"},
		{"--columns", "1", "-m", "xyz", "--context", "1"}, {"--columns", "1", "-m", "xyz", "-r", "1"},
		{"--columns", "1", "-m", "xyz", "--exclude", "x"}, {"--columns", "1", "-m", "xyz", "--duplicates"},
	} {
		if out, err := run(flags...); err == nil || out != "" {
			t.Fatal(flags, err, len(out))
		}
	}
}
