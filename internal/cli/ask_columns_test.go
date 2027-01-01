package cli

import (
	"os"
	"strings"
	"testing"
)

func TestAskColumnDraft(t *testing.T) {
	q := askFixture(t)
	q.columnPath, q.columnMatch, q.columns = "example.py", "limit", 6
	write := func(text string) {
		if err := os.WriteFile(q.columnPath, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	padding := strings.Repeat(".", 16000)
	write(padding + "limit = 17")
	d, err := q.prepare(t.Context())
	if err != nil || !strings.Contains(d.prompt, "limit = 17") || !strings.Contains(d.prompt, "UNRESOLVED") || len(d.prompt) > 450 {
		t.Fatal(d, err)
	}
	write(padding + "limit = 18")
	fresh, err := q.prepare(t.Context())
	if err != nil || fresh.id == d.id {
		t.Fatal(fresh, err)
	}
	for _, bad := range []string{"none", "password=sample-value-for-unit-test " + padding + "limit", strings.Repeat("limit", 4000), "limit\x1b[2K"} {
		write(bad)
		if _, err := q.prepare(t.Context()); err == nil {
			t.Fatal("accepted unsafe, missing or oversized selection")
		}
	}
	q.columnPath = ".hidden.py"
	write("limit = 20")
	if _, err := q.prepare(t.Context()); err == nil {
		t.Fatal("hidden file accepted")
	}
}

func TestAskColumnFlags(t *testing.T) {
	askFixture(t)
	for _, client := range []string{"kimi-k3", "grok-4.7", "codex", "claude"} {
		args := []string{client, "--preview", "--task", "What is limit?", "--file", "example.py", "--match", "limit", "--columns", "10"}
		var err error
		text := captureOutput(t, func() { err = askCommand(args) })
		if err != nil || !strings.Contains(text, "limit = 17") {
			t.Fatal(client, err, text)
		}
		for _, flags := range [][]string{{"--pair"}, {"--follow-locations"}, {"--answers-json"}, {"--edit", "example.py"}, {"--context", "example.py"}, {"--columns", "0"}, {"--match", ""}} {
			if err := askCommand(append(args, flags...)); err == nil {
				t.Fatal(client, flags)
			}
		}
		if err := askCommand(args[:len(args)-2]); err == nil {
			t.Fatal("accepted missing radius")
		}
	}
}
