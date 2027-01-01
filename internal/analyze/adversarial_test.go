package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// adversarialPaths are file paths a real repository can contain and that a
// regrouping reducer could misread. Each one is fed through every
// path-emitting reducer below.
var adversarialPaths = []struct{ name, path string }{
	{"space", "my dir/f.go"},
	{"tab", "my\tdir/f.go"},
	{"colon", "dir/my:dir/f.go"},
	{"colon+digits", "dir/sub:12/f.go"},
	{"colon+digits+slash", "dir/sub:12/f.go"},
	{"colon-in-final-name", "dir/f:12.go"},
	{"unicode", "日本語/dir/f.go"},
	{"quote", `my"dir/f.go`},
	{"dollar", "my$dir/f.go"},
	{"semicolon", "my;dir/f.go"},
	{"paren", "my(dir)/f.go"},
	{"deep", "a/b/c/d/e/f/g/f.go"},
	{"absolute", "/abs/dir/f.go"},
	{"relative", "./rel/dir/f.go"},
	{"trailing-digit-dir", "dir1/f.go"},
}

// pathReducers maps a ReduceForTest name to the one input line shape that
// reducer parses, with %s standing for the path. Every reducer that prints a
// path has an entry, so a new one must be added here too.
var pathReducers = map[string]string{
	"cc":           "%s:12:3: error: boom\n",
	"tsc":          "%s(12,3): error TS2322: bad type\n",
	"swift":        "%s:12:3: error: cannot convert value\n",
	"flake8":       "%s:12:3: E501 line too long\n",
	"pylint":       "%s:12:3: C0114: Missing module docstring (missing-module-docstring)\n",
	"rubocop":      "%s:12:3: C: Style/Documentation: Missing\n",
	"markdownlint": "%s:12:3 error MD013/line-length Line length\n",
	"hadolint":     "%s:12 DL3006 warning: Always tag the version\n",
	"grep":         "%s:12:NEEDLE here\n",
	"find":         "%s\n",
	"prettier":     "[warn] %s\n",
	"black":        "would reformat %s\n",
	"isort":        "ERROR: %s Imports are incorrectly sorted and/or formatted.\n",
	"yamllint":     "%s\n  12:3       error    boom  (colons)\n",
	"stylelint":    "%s\n  12:3  ✖  boom  length-zero-no-unit\n",
}

// TestReducersNeverFabricateAPath requires every path-emitting reducer to
// either refuse an adversarial path (print nothing, so the raw output passes
// through unchanged) or reproduce the path exactly — contiguously, or as the
// "dir/ name" regrouping the search and file-list reducers use. A reducer that
// prints a *different* path is the failure this test exists to catch: the
// reader cannot tell a wrong path from a right one, and nothing signals the
// loss.
func TestReducersNeverFabricateAPath(t *testing.T) {
	for name, tmpl := range pathReducers {
		for _, ap := range adversarialPaths {
			t.Run(name+"/"+ap.name, func(t *testing.T) {
				in := fmt.Sprintf(tmpl, ap.path)
				res := ReduceForTest(name, []byte(in))
				if res.Text == "" {
					return // refused: always safe
				}
				if strings.Contains(res.Text, ap.path) {
					return // the path is printed whole
				}
				dir, file := splitPath(ap.path)
				if dir != "." && strings.Contains(res.Text, dir+"/ "+file) {
					return // regrouped, but exact
				}
				t.Fatalf("the path %q was neither kept whole nor refused; the reducer printed:\n%s",
					ap.path, res.Text)
			})
		}
	}
}

// TestReduceGrepRefusesAColonicPath pins the specific ambiguity: grep separates
// fields with a colon and does not escape a colon inside a name, so
// "sub:12/f.go:1:x" would read as file "sub" with line 12. The reducer must
// refuse rather than print a wrong file and a wrong line.
func TestReduceGrepRefusesAColonicPath(t *testing.T) {
	// "sub:12/f.go" is a real path; the *first* colon-split reads it as file
	// "sub" with line 12, which is both a wrong file and a wrong line. A
	// second plain file keeps the numbering path (not the numberless one) so
	// the numbered branch is the one under test.
	for _, raw := range []string{
		"src/aaa.go:1:X\nsrc/bbb.go:2:Y\nsub:12/f.go:1:NEEDLE one\n",
		"src/aaa.go:1:X\nsrc/bbb.go:2:Y\nsrc/s:12/f.go:3:NEEDLE two\n",
		"src/aaa.go:1:X\nsrc/bbb.go:2:Y\nsrc/f:12.go:3:NEEDLE three\n",
	} {
		if res := ReduceForTest("grep", []byte(raw)); res.Text != "" {
			t.Fatalf("a colon inside a path must make grep refuse, got:\n%s", res.Text)
		}
	}
}

// The numbered form has its own guard: a line like "a:1:2/f.go:3:X" matches
// the "path:LINE:content" shape, with the *first* colon-split reading file "a"
// and line 1, so both branches must refuse independently. Two lines are used so
// every line matches the numbered shape and that branch is the one taken.
func TestReduceGrepRefusesAColonicPathInTheNumberedForm(t *testing.T) {
	// "src/a.go:5:src/x.go:9:boom" is genuinely ambiguous: it reads either as
	// file "src/a.go" line 5 with content "src/x.go:9:boom", or as the file
	// "src/a.go:5:src/x.go" at line 9. Both lines match the numbered shape, so
	// the numbered branch is the one taken and its guard must refuse.
	raw := "src/a.go:5:src/x.go:9:boom\nsrc/b.go:1:clean\n"
	if res := ReduceForTest("grep", []byte(raw)); res.Text != "" {
		t.Fatalf("an ambiguous numbered line must make grep refuse, got:\n%s", res.Text)
	}
}

// A colon in the *content* is ordinary and must not disable the regrouping:
// "src/f.go:5:key: value" is one match, not an ambiguous path.
func TestReduceGrepKeepsContentWithColons(t *testing.T) {
	raw := "src/a.go:5:key: value\nsrc/a.go:6:other: thing\nsrc/b.go:9:third: one\n"
	res := ReduceForTest("grep", []byte(raw))
	if res.Text == "" {
		t.Fatal("ordinary colons in the matched text must not disable the regrouping")
	}
	for _, want := range []string{"src/a.go", "src/b.go", "key: value", "other: thing"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("lost %q:\n%s", want, res.Text)
		}
	}
}

// The no-line-number form ("path:content", what ripgrep prints to a pipe) has
// the same ambiguity and must refuse on a colon inside the path too.
func TestReduceGrepRefusesColonicPathInTheNumberlessForm(t *testing.T) {
	raw := "src/a.go:X\nsub:12/f.go:NEEDLE\n"
	if res := ReduceForTest("grep", []byte(raw)); res.Text != "" {
		t.Fatalf("the numberless form must refuse a colonic path, got:\n%s", res.Text)
	}
}
