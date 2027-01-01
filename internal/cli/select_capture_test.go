package cli

import (
	"os"
	"strings"
	"testing"
)

func TestCaptureCLI(t *testing.T) {
	tempProject(t)
	const data = "region=eu\nkey=0045 rev=42\n"
	if err := os.WriteFile("events.log", []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	check := func(input string, pass bool, args ...string) {
		t.Helper()
		setStdin(t, input, func() {
			var err error
			out := captureOutput(t, func() { err = Run(append([]string{"select", "--capture", `key=(\d+) rev=(\d+)`}, args...)) })
			if pass {
				if err != nil || out != `[{"line":2,"values":["0045","42"]},{"line":1,"values":["eu"]}]`+"\n" {
					t.Fatal(out, err)
				}
			} else if err == nil || out != "" {
				t.Errorf("accepted %v: %s", args, out)
			}
		})
	}
	for _, path := range []string{"-", "events.log"} {
		check(data, true, "--capture", "region=(.+)", path)
	}
	for _, args := range [][]string{
		{"--values", "events.log"}, {"--scope", "events.log"}, {"--duplicates", "events.log"},
		{"--capture", "bad", "events.log"}, {"--max-chars", "2", "-"}, {"-m", "key", "-"}, {"-", "events.log"}, {},
	} {
		check(data, false, args...)
	}
	check(data+data, false, "-")
	check(data+strings.Repeat("x", 2<<20), false, "-")
}
