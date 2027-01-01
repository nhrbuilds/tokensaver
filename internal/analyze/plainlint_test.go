package analyze

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var foldedLint = regexp.MustCompile(`^(.*?)(\d+(?::\d+)+|\d+)((?:,\d+(?::\d+)*)*)((?: {2,}|: )(?:error|warning|note).*)$`)

// expandFindings lists one normalized entry per finding position, with the
// file, so a plain report and its folded view can be compared as multisets.
func expandFindings(text string) []string {
	var out []string
	file := ""
	spaces := regexp.MustCompile(`\s+`)
	for _, line := range strings.Split(text, "\n") {
		if m := foldedLint.FindStringSubmatch(line); m != nil {
			for _, pos := range strings.Split(m[2]+m[3], ",") {
				out = append(out, spaces.ReplaceAllString(file+"|"+strings.TrimSpace(m[1])+pos+m[4], " "))
			}
		} else if strings.HasPrefix(line, "/") {
			file = line
		}
	}
	slices.Sort(out)
	return out
}

func TestPlainLintFixtures(t *testing.T) {
	for _, family := range foldedFamilies {
		for _, c := range loadFixtures(t, family) {
			t.Run(family+"/"+c.name, func(t *testing.T) {
				res := ReduceForTest(family, c.raw)
				if *updateFixtures {
					writeWant(t, family, c.name, res.Text)
					return
				}
				if !Same(res.Text, string(c.want)) {
					t.Fatalf("reduction changed:\n--- got ---\n%s\n--- want ---\n%s", res.Text, c.want)
				}
				if len(res.Text) >= len(c.raw) {
					t.Fatalf("not smaller: %d >= %d", len(res.Text), len(c.raw))
				}
				// --pretty wraps messages, so it is pinned by the .want file only.
				if c.name != "pretty" {
					if got, want := expandFindings(res.Text), expandFindings(string(c.raw)); len(want) == 0 || !slices.Equal(got, want) {
						t.Fatalf("findings differ:\n got %q\nwant %q", got, want)
					}
				}
			})
		}
	}
}

func TestPlainLintKeepsArgv(t *testing.T) {
	for _, argv := range [][]string{{"eslint", "a.js"}, {"npx", "eslint", "a.js"}, {"mypy", "--pretty", "a.py"}} {
		p, ok := Analyze(argv)
		if !ok || !slices.Equal(p.Argv, argv) {
			t.Fatalf("%q: ok=%v argv=%q", argv, ok, p.Argv)
		}
	}
	for _, argv := range [][]string{{"eslint", "--format", "stylish", "a.js"}, {"eslint", "-f", "json"}, {"mypy", "--output=json", "a.py"}, {"mypy", "-O", "json"}, {"dmypy", "run"}} {
		if _, ok := Analyze(argv); ok {
			t.Fatalf("%q must pass through", argv)
		}
	}
}

func TestPlainLintFolding(t *testing.T) {
	eslint := "\n/w/a.js\n  3:1  error    'bar' is not defined  no-undef\n  4:1  error    'bar' is not defined  no-undef\n\n✖ 2 problems (2 errors, 0 warnings)\n"
	if got, want := ReduceForTest("eslint", []byte(eslint)).Text, "/w/a.js\n  3:1,4:1  error  'bar' is not defined  no-undef\n✖ 2 problems (2 errors, 0 warnings)"; got != want {
		t.Fatalf("got %q", got)
	}
	// A note keeps its error in place.
	mypy := "a.py:1: error: E  [c]\na.py:2: error: E  [c]\na.py:2: note: N\na.py:3: error: E  [c]\na.py:4: error: E  [c]\n"
	if got, want := ReduceForTest("mypy", []byte(mypy)).Text, "a.py:1,3,4: error: E  [c]\na.py:2: error: E  [c]\na.py:2: note: N"; got != want {
		t.Fatalf("got %q", got)
	}
}

func TestPlainLintRefusesUnknownShapes(t *testing.T) {
	for tool, inputs := range map[string][]string{
		"eslint": {
			"", `[{"filePath":"/w/a.js","messages":[]}]`, "/w/a.js: line 1, col 1, Error - x (y)\n",
			"\nOops! Something went wrong! :(\n\nESLint: 10.17.0\n",
			// A multi-line message.
			"/w/a.js\n  1:1  error  first\nsecond  rule\n\n✖ 1 problem (1 error, 0 warnings)\n",
			// The count does not match the summary.
			"/w/a.js\n  1:1  error  x  r\n\n✖ 2 problems (2 errors, 0 warnings)\n",
		},
		"mypy": {"", "Success: no issues found in 1 source file\n", `{"file":"a.py","line":1}`, "Traceback (most recent call last):\n  File \"x\"\n"},
	} {
		for _, in := range inputs {
			if res := ReduceForTest(tool, []byte(in)); res.Text != "" {
				t.Errorf("%s claimed %q: %q", tool, in, res.Text)
			}
		}
	}
}
