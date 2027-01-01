package analyze

import (
	"slices"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestPathListingOptions(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYZE", "")
	for _, args := range [][]string{
		{"rg", "--files"}, {"ripgrep", "--no-config", "--sort", "path", "--files", "-g", "*.go", "--", "src"},
		{"rg", "--files", "--glob=*.swift", "--hidden"}, {"git", "ls-files"},
		{"git", "-C", "repo", "ls-files", "--others", "--exclude-standard", "--", "-z"},
	} {
		p, ok := PathListing(args)
		if !ok || p.Name != "paths" || p.Reduce == nil || !slices.Equal(args, p.Argv) {
			t.Fatal(args, p)
		}
	}
	for _, args := range [][]string{
		{}, {"rg", "--", "--files"}, {"rg", "-g", "--files", "x"}, {"rg", "--files", "--json"},
		{"rg", "--files", "--null"}, {"rg", "--files", "-0"}, {"rg", "--files", "--stats"},
		{"rg", "--files", "--path-separator=!"}, {"git", "ls-files", "--stage"}, {"git", "ls-files", "--format=%(path)"},
		{"git", "ls-files", "-z"}, {"git", "ls-files", "-s"}, {"git", "ls-files", "--eol"},
		{"git", "status"}, {"git", "diff", "--name-only"}, {"ls", "--files"},
	} {
		if _, ok := PathListing(args); ok {
			t.Fatal(args)
		}
	}
	t.Setenv("TOKENSAVER_ANALYZE", "off")
	if _, ok := PathListing([]string{"git", "ls-files"}); ok {
		t.Fatal("disabled")
	}
}

func TestPathListingOrder(t *testing.T) {
	source := "first\n/one\n/two\nlib/a\nlib/a\nx/y\nlib/b\nlib/日本語\n./folder/\n" + strings.Repeat("src/core/worker/error.go\n", 300)
	got := reduceFind([]byte(source))
	if !got.Cut || !strings.HasPrefix(got.Text, guard.PathsHeader+"first\n/one\n/two\nlib/ a a\nx/y\nlib/ b 日本語\n./folder/\n") || !guard.SamePaths([]byte(source), []byte(got.Text)) {
		t.Fatal(got)
	}
	for line := range strings.SplitSeq(got.Text, "\n") {
		if len(line) > 512 {
			t.Fatal("oversized group")
		}
	}
	if r := reduceFind([]byte(source + "src/password=synthetic-check\n")); r.Cut {
		t.Fatal("credential path grouped")
	}
	for _, bad := range []string{"bad/path \n", "other dir/file\n", "abc\t\n", "x\u00a0y\n", "foo/\u202ebar\n", "foo/\x00\n", "x\xff\n", "x\r\n", "git: failure\n", "find:warning\n", "src/abc:def\n", "src/\x1b[0m\n", "\n", "\"foo/bar\"\n", "no/lf"} {
		if got := reduceFind([]byte(source + bad)); got.Text != "" {
			t.Fatalf("accepted %q", bad)
		}
	}
}
