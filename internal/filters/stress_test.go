package filters

import (
	"strings"
	"testing"
	"time"
)

// Stress: hostile filter definitions and outputs must not panic, hang or
// silently misbehave.
func TestStressHugeInputThroughEveryStage(t *testing.T) {
	reg := BuiltinRegistry()
	e, ok := reg.Lookup("shellcheck")
	if !ok {
		t.Fatal("no shellcheck filter")
	}
	// Four hundred thousand lines through strip, truncate, head/tail and
	// max lines at once.
	var b strings.Builder
	for i := 0; i < 400000; i++ {
		b.WriteString("In script.sh line 3:\nif [[ $1 == \"\" ]]\n     ^-- SC2236: Use -z instead of ! -n.\n\n")
	}
	start := time.Now()
	out := e.Apply(b.String())
	if len(out) >= b.Len() {
		t.Fatalf("filter did not shrink %d bytes", b.Len())
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("filter took %s", d)
	}
}

func TestStressPathologicalRegexps(t *testing.T) {
	// Nested quantifiers are the classic catastrophic-backtracking shape.
	// Go regexps are linear time; this guards the guarantee.
	src := `
[filters.weird]
description = "d"
match_command = "^(a+)+$"
strip_lines_matching = ["^(a|aa)*$", "(x+x+)+y"]
replace = [{ pattern = "(a*)*b", replacement = "c" }]
`
	l := Load([]byte(src), SourceUser)
	if len(l.Problems) != 0 {
		t.Fatalf("unexpected problems: %v", l.Problems)
	}
	if len(l.Entries) != 1 {
		t.Fatalf("expected one filter, got %d", len(l.Entries))
	}
	done := make(chan string, 1)
	go func() {
		done <- l.Entries[0].Apply(strings.Repeat("a", 100000) + "b")
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("pathological regexp did not terminate")
	}
}

func TestStressHostileFilterFiles(t *testing.T) {
	cases := []string{
		strings.Repeat("[filters.x]\n", 100000), // repeated tables
		"[filters.x]\ndescription=\"d\"\nmatch_command='^x'\n" + strings.Repeat("# comment\n", 100000),
		"[[tests.x]]\n" + strings.Repeat("name=\"n\"\ninput=\"i\"\nexpected=\"e\"\n", 50000),
		"\x00\x01\x02 binary garbage",
		strings.Repeat("[filters.\"", 10000), // unterminated names
	}
	for i, src := range cases {
		l := Load([]byte(src), SourceUser)
		// Loading must terminate and never panic; problems are expected.
		for _, e := range l.Entries {
			_ = e.Apply("x\n")
		}
		_ = i
	}
}

func TestStressUnicodeAndInvalidUTF8(t *testing.T) {
	f := Filter{
		Description:        "d",
		MatchCommand:       "^x",
		StripLinesMatching: []string{"^drop"},
		TruncateLinesAt:    10,
		MaxLines:           5,
	}
	if err := f.compile(); err != nil {
		t.Fatal(err)
	}
	out := f.Apply("keep é🙂\nDrop this line\nkeep \xff\xfe bad utf8\n" + strings.Repeat("line\n", 100))
	if !strings.Contains(out, "é🙂") {
		t.Fatalf("unicode line lost: %q", out)
	}
	if strings.Contains(out, "Drop this line") {
		t.Fatal("strip_lines_matching did not apply")
	}
	if lines := strings.Count(out, "\n") + 1; lines > 5 {
		t.Fatalf("max_lines not applied: %d lines", lines)
	}
}
