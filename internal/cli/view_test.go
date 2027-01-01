package cli

import (
	"os"
	"strings"
	"testing"
)

func TestReadView(t *testing.T) {
	tempProject(t)
	const source = "a\r\nb\n"
	if err := os.WriteFile("example.txt", []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		var err error
		got := captureOutput(t, func() { err = Run(append([]string{"read", "--quiet"}, args...)) })
		return got, err
	}
	first, err := run("--since", "view", "example.txt")
	tag, body, ok := strings.Cut(first, "\n")
	if err != nil || !ok || !strings.HasPrefix(tag, "view:") || body != source {
		t.Fatal(first, err)
	}
	if got, err := run("--since", tag, "example.txt"); err != nil || got != "view unchanged\n" {
		t.Fatal(got, err)
	}
	if got, err := run("example.txt"); err != nil || got != source {
		t.Fatal(got, err)
	}
	for _, args := range [][]string{{"--since", "invalid", "example.txt"}, {"--since", "view", "example.txt", "example.txt"}, {"--since", "view", "--adaptive", "example.txt"}} {
		if got, err := run(args...); err == nil {
			t.Fatal(args, got)
		}
	}
}
