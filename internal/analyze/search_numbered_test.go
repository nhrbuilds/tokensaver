package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestCompactNumberedSearch(t *testing.T) {
	const path = "pkg/a file.go"
	var source strings.Builder
	for i := 1; i <= 130; i++ {
		fmt.Fprintf(&source, "%s:%d:\tif err != nil {\n", path, i*3)
	}
	source.WriteString("pkg/a file.go:400:warning: x\npkg/a file.go:401:warning: x\n")
	source.WriteString("pkg/a file.go:402:ERROR bad\npkg/a file.go:403:ERROR bad\n")
	source.WriteString("lib/index.ts:42:  key: 値\npkg/a file.go:505:\n")
	raw := []byte(source.String())
	count := 0
	got := compactSearch(raw, func(string) bool { count++; return true })
	if count != 2 || !got.Cut || !guard.SameSearch(raw, []byte(got.Text)) || len(got.Text) >= len(raw)/2 {
		t.Fatalf("count=%d %q", count, got.Text)
	}
	for _, want := range []string{"3,6,9,12,", "192:\tif err != nil {\n195,", "400:warning: x\n401:warning: x", "402:ERROR bad\n403:ERROR bad", "42:  key: 値", "505:"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("missing %q in %s", want, got.Text)
		}
	}
	if got := compactSearch(raw, func(s string) bool { return s == path }); got.Text != "" {
		t.Fatal("accepted missing second file")
	}
}

func TestCompactNumberedSearchRefuses(t *testing.T) {
	for _, line := range []string{"", "a/b:1:missing LF", "a/b:1:\xff\n", "a/b:1:term\x1b[31m\n", "a/b:1:zero\x00\n", "1:text\n", "a/b::bad\n", "a/b:00:bad\n", "a/b:1:lib/x:20:thing\n", "a/b:22:foo\r\n", " foo.go:1:x\n"} {
		if got := compactSearch([]byte(line), func(string) bool { return true }); got.Text != "" {
			t.Errorf("accepted %q", line)
		}
	}
	for _, args := range [][]string{{"rg", "--column", "-n", "TODO"}, {"grep", "-nb", "x"}, {"rg", "-n", "--heading", "x"}, {"rg", "--vimgrep", "x"}, {"rg", "--field-match-separator=|", "x"}} {
		if _, ok := planGrep(args); ok {
			t.Errorf("changed output format %v", args)
		}
	}
	for _, args := range [][]string{{"rg", "--", "-n"}, {"rg", "-g", "-n", "x"}, {"rg", "-gmain", "x"}, {"grep", "x"}} {
		if numberedGrep(args) {
			t.Errorf("inferred numbered output %v", args)
		}
	}
	for _, args := range [][]string{{"grep", "-rnH", "x"}, {"rg", "--line-number", "x"}, {"rg", "-n", "x"}} {
		if !numberedGrep(args) {
			t.Errorf("missed -n %v", args)
		}
	}
}
