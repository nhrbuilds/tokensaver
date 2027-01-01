package analyze

import (
	"flag"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

// The fixture harness drives every analyzer against real captured output
// under testdata/<family>/<case>.raw and pins the reduced text in
// <case>.want. Regenerate the .want files after an intentional change:
//
//	go test ./internal/analyze -run Fixture -update-fixtures
var updateFixtures = flag.Bool("update-fixtures", false, "rewrite the analyzer .want fixtures")

// fixtureCase is one captured output and its expected reduction.
type fixtureCase struct {
	name      string
	raw, want []byte
}

func loadFixtures(t *testing.T, family string) []fixtureCase {
	t.Helper()
	dir := filepath.Join("testdata", family)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("no fixtures for %s: %v", family, err)
	}
	var cases []fixtureCase
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".raw")
		if !ok {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join(dir, name+".want"))
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		cases = append(cases, fixtureCase{name: name, raw: raw, want: want})
	}
	sort.Slice(cases, func(i, j int) bool { return cases[i].name < cases[j].name })
	if len(cases) == 0 {
		t.Fatalf("no .raw fixtures in %s", dir)
	}
	return cases
}

// fixtureFamilies lists the families with real captured fixtures. A family
// is added together with its first fixture, and the registry test below
// keeps the two in step.
var fixtureFamilies = []string{"git-diff", "npm-audit", "pip-list", "ls-recursive", "tree", "docker-ps", "docker-images", "docker-logs", "kubectl-describe", "kubectl-logs"}

// foldedFamilies list several positions on one line, so their no-loss check is
// per finding, in TestPlainLintFixtures.
var foldedFamilies = []string{"eslint", "mypy"}

// TestFixtures runs each fixture family: the reducer's output must match the
// pinned .want file, and the no-loss invariant must hold.
func TestFixtures(t *testing.T) {
	for _, family := range fixtureFamilies {
		t.Run(family, func(t *testing.T) {
			for _, c := range loadFixtures(t, family) {
				t.Run(c.name, func(t *testing.T) {
					res := ReduceForTest(family, c.raw)
					if *updateFixtures {
						writeWant(t, family, c.name, res.Text)
						return
					}
					if c.want == nil {
						t.Fatalf("missing .want for %s/%s; run with -update-fixtures", family, c.name)
					}
					if !Same(res.Text, string(c.want)) {
						t.Fatalf("reduction changed:\n--- got ---\n%s\n--- want ---\n%s", res.Text, c.want)
					}
					RequireNoLoss(t, c.raw, res.Text)
				})
			}
		})
	}
}

func writeWant(t *testing.T, family, name, text string) {
	t.Helper()
	path := filepath.Join("testdata", family, name+".want")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Same compares a reducer's text with a fixture, ignoring trailing newlines.
func Same(got, want string) bool {
	return strings.TrimRight(got, "\r\n") == strings.TrimRight(want, "\r\n")
}

// RequireNoLoss is the accuracy invariant every reduction must satisfy: each
// distinct error-like line of the raw output still appears in the reduced
// text, normalized to whitespace. A reducer that refuses (empty text) is
// always safe — the caller falls through to the lossless path.
func RequireNoLoss(t *testing.T, raw []byte, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" {
		return
	}
	norm := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, text)
	for _, line := range guard.DiagnosticLines(raw) {
		compact := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, line)
		if !strings.Contains(norm, compact) {
			t.Errorf("diagnostic line lost in the reduction:\n%s", line)
		}
	}
}

// TestFixtureFamiliesRegistered keeps the fixture directories and the
// reducer registry in step: a family with fixtures must be a registered
// reducer name, so a typo in either list fails.
func TestFixtureFamiliesRegistered(t *testing.T) {
	entries, err := os.ReadDir("testdata")
	if err != nil {
		if os.IsNotExist(err) {
			return
		}
		t.Fatal(err)
	}
	registered := map[string]bool{}
	for _, name := range ReducerNames() {
		registered[name] = true
	}
	listed := map[string]bool{}
	for _, f := range append(slices.Clone(fixtureFamilies), foldedFamilies...) {
		listed[f] = true
		if !registered[f] {
			t.Errorf("fixture family %s is not a registered reducer name", f)
		}
	}
	for _, e := range entries {
		if e.IsDir() && !listed[e.Name()] {
			t.Errorf("testdata/%s has fixtures but is not in fixtureFamilies", e.Name())
		}
	}
}

// FuzzReducers feeds arbitrary bytes to every reducer. A reducer must never
// panic and must never emit more text than it read, beyond a small hint.
func FuzzReducers(f *testing.F) {
	f.Add([]byte("error: something failed\n"))
	f.Add([]byte("=== RUN TestX\n--- FAIL: TestX\n"))
	f.Add([]byte{0, 1, 2, 0xff, 0xfe, '\n'})
	f.Add([]byte(strings.Repeat("line\n", 5000)))
	names := ReducerNames()
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		for _, name := range names {
			res := ReduceForTest(name, raw)
			if len(res.Text) > len(raw)+1024 {
				t.Fatalf("%s: text (%d) is longer than raw (%d)", name, len(res.Text), len(raw))
			}
		}
	})
}
