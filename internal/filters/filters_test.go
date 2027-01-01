package filters

import (
	"strings"
	"testing"
)

func load(t *testing.T, src string) Loaded {
	t.Helper()
	return Load([]byte(src), SourceUser)
}

// one compiles a single filter from a TOML body that already contains the
// [filters.a] table.
func one(t *testing.T, body string) Filter {
	t.Helper()
	l := load(t, "[filters.a]\n"+body)
	if len(l.Problems) != 0 {
		t.Fatalf("unexpected problems: %v", l.Problems)
	}
	if len(l.Entries) != 1 {
		t.Fatalf("expected one filter, got %d", len(l.Entries))
	}
	return l.Entries[0].Filter
}

func TestStages(t *testing.T) {
	const head = "description = \"d\"\nmatch_command = \"^x\"\n"
	cases := []struct {
		name, body, in, want string
	}{
		{"strip ansi", "strip_ansi = true\n", "\x1b[31mred\x1b[0m\n", "red\n"},
		{"strip ansi off", "", "\x1b[31mred\x1b[0m\n", "\x1b[31mred\x1b[0m\n"},
		{"replace", "replace = [{ pattern = \"foo\", replacement = \"bar\" }]\n", "foo\n", "bar\n"},
		{"replace keeps groups", "replace = [{ pattern = \"v([0-9]+)\", replacement = \"version $1\" }]\n", "v12\n", "version 12\n"},
		{"strip lines", "strip_lines_matching = [\"^noise\"]\n", "noise\na\nnoise\nb\n", "a\nb\n"},
		{"keep lines", "keep_lines_matching = [\"^keep\"]\n", "keep1\ndrop\nkeep2\n", "keep1\nkeep2"},
		{"truncate lines", "truncate_lines_at = 5\n", "abcdefgh\nshort\n", "abcd…\nshort\n"},
		{"truncate keeps exact width", "truncate_lines_at = 5\n", "abcde\n", "abcde\n"},
		{"truncate counts runes", "truncate_lines_at = 3\n", "héllo\n", "hé…\n"},
		{"head lines", "head_lines = 2\n", "a\nb\nc\n", "a\nb"},
		{"tail lines", "tail_lines = 2\n", "a\nb\nc\n", "c\n"},
		{"max lines", "max_lines = 2\n", "a\nb\nc", "a\nb"},
		{"on empty", "strip_lines_matching = [\"^noise\"]\non_empty = \"nothing\"\n", "noise\n", "nothing"},
		{"on empty ignores blank input", "on_empty = \"nothing\"\n", "", "nothing"},
		{"no on empty keeps empty", "", "", ""},
		{"replace runs before line stages", "replace = [{ pattern = \"noise\", replacement = \"quiet\" }]\nstrip_lines_matching = [\"^quiet\"]\n", "noise\nkeep\n", "keep\n"},
		{"head runs before max lines", "head_lines = 3\nmax_lines = 2\n", "a\nb\nc\nd\ne", "a\nb"},
		{"tail runs before max lines", "tail_lines = 3\nmax_lines = 2\n", "a\nb\nc\nd\ne", "c\nd"},
		{"match output short-circuits", "match_output = [{ pattern = \"ERROR\", message = \"failed\" }]\nmax_lines = 1\n", "ERROR one\nERROR two\n", "failed"},
		{"match output unless", "match_output = [{ pattern = \"ERROR\", message = \"failed\", unless = \"retry\" }]\n", "ERROR retry later\n", "ERROR retry later\n"},
		{"match output runs after replace", "replace = [{ pattern = \"warn\", replacement = \"ERROR\" }]\nmatch_output = [{ pattern = \"ERROR\", message = \"failed\" }]\n", "warn x\n", "failed"},
		{"trailing newline is preserved", "strip_lines_matching = [\"^noise\"]\n", "a\nnoise\n", "a\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := one(t, head+c.body)
			if got := f.Apply(c.in); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestParseRejectsUnknownKeys(t *testing.T) {
	for name, src := range map[string]string{
		"unknown filter key": "[filters.a]\ndescription = \"d\"\nmatch_command = \"^x\"\nfilter_stderr = true\n",
		"unknown table":      "[other]\nkey = 1\n",
		"unknown test key":   "[filters.a]\ndescription = \"d\"\nmatch_command = \"^x\"\n[[tests.a]]\nname = \"n\"\ninput = \"\"\nexpected = \"\"\noutput = \"x\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			l := load(t, src)
			if len(l.Problems) == 0 || len(l.Entries) != 0 {
				t.Fatalf("expected a rejected file, got %v and %d filters", l.Problems, len(l.Entries))
			}
		})
	}
}

func TestLoadReportsBadFilters(t *testing.T) {
	src := `[filters.good]
description = "d"
match_command = "^x"

[filters.both]
description = "d"
match_command = "^x"
strip_lines_matching = ["^a"]
keep_lines_matching = ["^b"]

[filters.heads]
description = "d"
match_command = "^x"
head_lines = 1
tail_lines = 1

[filters.regex]
description = "d"
match_command = "^(x"

[filters.nodesc]
match_command = "^x"

[filters.negative]
description = "d"
match_command = "^x"
max_lines = -1

[filters."bad name"]
description = "d"
match_command = "^x"

[[tests.missing]]
name = "n"
input = ""
expected = ""

[[tests.good]]
name = ""
input = ""
expected = ""
`
	l := load(t, src)
	if len(l.Entries) != 1 || l.Entries[0].Name != "good" {
		t.Fatalf("expected only the good filter, got %+v", l.Entries)
	}
	if len(l.Problems) != 8 {
		t.Fatalf("expected eight problems, got %d: %v", len(l.Problems), l.Problems)
	}
	if len(l.Tests) != 0 {
		t.Fatalf("expected no usable tests, got %+v", l.Tests)
	}
	for _, want := range []string{"not both", "not both", "match_command", "description is required", "negative", "letters", "did not load", "name is required"} {
		found := false
		for _, p := range l.Problems {
			if strings.Contains(p, want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("no problem mentions %q: %v", want, l.Problems)
		}
	}
}

func TestMatches(t *testing.T) {
	// A regex word boundary is \b. In a TOML basic string the backslash must
	// be doubled, so the file carries \\b and the regex sees \b.
	f := one(t, "description = \"d\"\nmatch_command = \"^git status\\\\b\"\nexclude_command = \"--porcelain\"\n")
	if !f.Matches("git status --short") {
		t.Fatal("expected a match")
	}
	if f.Matches("git status --porcelain") {
		t.Fatal("exclude_command must win")
	}
	if f.Matches("sudo git status") {
		t.Fatal("anchored pattern must not match a prefixed command")
	}
}

func TestSame(t *testing.T) {
	if !Same("a\nb\n", "a\nb") || !Same("a\r\n", "a") || Same("a\n", "a\nb") {
		t.Fatal("trailing newlines must be ignored, everything else compared")
	}
}
