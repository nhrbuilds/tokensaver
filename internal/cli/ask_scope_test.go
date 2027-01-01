package cli

import (
	"os"
	"strings"
	"testing"
)

func TestAskWithinPreview(t *testing.T) {
	q := askFixture(t)
	q.targets = []string{"example.py"}
	q.within = []string{"cost"}
	q.contextFiles = []string{"check.py"}
	q.contextMatches = []string{"cost()"}
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	hidden := "def other():\n    return 50\n"
	source := "def cost():\n    return 2\n" + hidden
	write("example.py", source)
	write("check.py", "def test_cost():\n    assert cost() == 3\n"+hidden)
	d, err := q.prepare(t.Context())
	if err != nil || strings.Contains(d.prompt, "other") || !strings.Contains(d.prompt, "assert cost() == 3") || !strings.Contains(d.prompt, "2|    return 2") {
		t.Fatal(err, d.prompt)
	}
	write("example.py", source+"# changed outside the function\n")
	updated, err := q.prepare(t.Context())
	if err != nil || updated.id == d.id {
		t.Fatal("stale approval", err)
	}
	q.contextMatches = []string{"absent"}
	if _, err = q.prepare(t.Context()); err == nil {
		t.Fatal("accepted missing context")
	}
}

func TestWithinFlags(t *testing.T) {
	for _, args := range [][]string{{"--within", "cost"}, {"--context-match", "cost"}, {"--within", "cost", "--edit", "a.py", "--create", "b.py"}} {
		if err := askCommand(append([]string{"claude", "--task", "Update", "--preview"}, args...)); err == nil || (!strings.Contains(err.Error(), "--within") && !strings.Contains(err.Error(), "--context-match")) {
			t.Fatal(args, err)
		}
	}
	for _, args := range [][]string{{"--numbered"}, {"--match", "cost"}, {"--focus", "cost"}, {"--create", "b.py"}, {"--replace", "--match", "cost"}} {
		if err := patchCommand(append(append([]string{"prompt", "--task", "Update", "--within", "cost"}, args...), "a.py")); err == nil || !strings.Contains(err.Error(), "--within") {
			t.Fatal(args, err)
		}
	}
}
