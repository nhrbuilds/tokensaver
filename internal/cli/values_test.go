package cli

import (
	"os"
	"strings"
	"testing"
)

func TestSelectValuesCLI(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("cache.ini", []byte("[cache]\nregion=east-3\nttl=421\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"select", "--values", "cache.ini#/cache/region", "cache.ini#/cache/ttl"}) })
	if err != nil || got != "[\"east-3\",\"421\"]\n" {
		t.Fatal(err, got)
	}
	for _, args := range [][]string{{}, {"--duplicates"}, {"--context", "0", "cache.ini#/cache/ttl"}, {"-m", "ttl", "cache.ini#/cache/ttl"}, {"--max-chars", "4", "cache.ini#/cache/ttl"}, {"cache.ini#/cache/ttl", "absent.ini#/key"}} {
		got = captureOutput(t, func() { err = Run(append([]string{"select", "--values"}, args...)) })
		if err == nil || got != "" {
			t.Errorf("%v: %q %v", args, got, err)
		}
	}
}

func TestCompareValuesCLI(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("cache.ini", []byte("[cache]\nregion=east-3\nnext=east-3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	got := captureOutput(t, func() {
		err = Run([]string{"select", "--values", "cache.ini#/cache/region", "vs", "cache.ini#/cache/next"})
	})
	if err != nil || got != "[{\"equal\":true,\"left\":\"east-3\",\"right\":\"east-3\"}]\n" {
		t.Fatal(err, got)
	}
}

func TestAskSettings(t *testing.T) {
	q := askFixture(t)
	q.tasks = []string{"Are both package versions equal?"}
	q.settings = []string{"a.toml#/version", "vs", "b.yaml#/v"}
	if err := os.WriteFile("a.toml", []byte("version='4.8'\nother='unselected'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	write := func(s string) {
		if err := os.WriteFile("b.yaml", []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("v: '4.8'\n")
	d, err := q.prepare(t.Context())
	if err != nil || !strings.Contains(d.prompt, "\"equal\":true") || strings.Contains(d.prompt, "unselected") {
		t.Fatal(err, d.prompt)
	}
	for _, client := range []string{"codex", "claude", "opencode", "kimi-k3", "grok-4.7"} {
		out := captureOutput(t, func() {
			err = Run(append([]string{"ask", client, "--task", q.tasks[0], "--preview", "--values"}, q.settings...))
		})
		if err != nil || out != d.prompt {
			t.Fatal(client, out, err)
		}
	}
	write("v: '4.9'\n")
	changed, err := q.prepare(t.Context())
	if err != nil || changed.id == d.id || !strings.Contains(changed.prompt, "\"equal\":false") {
		t.Fatal(changed, err)
	}
	for _, flags := range [][]string{{"--pair"}, {"--follow-locations"}, {"--file", "example.py", "--match", "limit", "--columns", "2"}, {"--edit", "example.py"}, {"--review-json"}} {
		args := append([]string{"ask", "codex", "--task", q.tasks[0], "--preview", "--values"}, flags...)
		if err := Run(append(args, q.settings...)); err == nil {
			t.Errorf("accepted %v", flags)
		}
	}
	write("v: 'ok'\npassword: sample-value-for-unit-test\n")
	if _, err := q.prepare(t.Context()); err == nil {
		t.Fatal("exposed sensitive file")
	}
}
