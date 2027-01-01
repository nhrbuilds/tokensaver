package inspect

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"tokensaver/internal/condense"
)

func TestScopeRanges(t *testing.T) {
	src := []byte("package app\r\n" +
		"// Check docs\r\nfunc (a T) run(){\r\n  println(\"literal.+\")\r\n}\r\n" +
		"func omit(){}\r\n" +
		"func second(){\r\n  // literal.+\r\n}\r\n")
	got, err := ScopeRanges(t.Context(), "app.go", []string{"absent", "literal.+"}, src)
	if err != nil || len(got) != 2 || got[0].First != 2 || got[0].Last != 5 || got[1].First != 7 || got[1].Last != 9 ||
		!strings.HasPrefix(string(src[got[0].Start:got[0].End]), "// Check docs\r\n") ||
		!strings.HasSuffix(string(src[got[0].Start:got[0].End]), "}\r\n") || got[1].End != len(src) {
		t.Fatalf("wrong method excerpts: %+v, %v", got, err)
	}
	if got, err := ScopeRanges(t.Context(), "app.go", []string{"LITERAL.+"}, src); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestScopeRangesInnerAndSharedLines(t *testing.T) {
	src := []byte("class Outer:\n    def outer(self):\n        x = 1\n        def inner():\n            return 'needle'\n        return inner()\n")
	got, err := ScopeRanges(t.Context(), "a.py", []string{"needle"}, src)
	if err != nil || len(got) != 1 || got[0].First != 4 || got[0].Last != 5 {
		t.Fatal(got, err)
	}
	// Two matching calls occupy one line shared by separate declarations.
	src = []byte("package app\nfunc a(){\n println(1) }; func b(){ println(2)\n}\nfunc skip(){}")
	got, err = ScopeRanges(t.Context(), "a.go", []string{"println"}, src)
	if err != nil || len(got) != 1 || got[0].First != 2 || got[0].Last != 4 {
		t.Fatal(got, err)
	}
	// The second overlapping hit spans the end of the inner scope.
	src = []byte("one\ntwo\nthree\naaaa\nfive\nsix\nseven")
	list := []Symbol{
		{Kind: "func", Name: "inner", Start: 14, End: 17, First: 4, Last: 4},
		{Kind: "component", Name: "outer", Start: 0, End: len(src), First: 1, Last: 7},
	}
	got, err = scopeRanges(t.Context(), []string{"aaa"}, src, list)
	if err != nil || !slices.Equal(got, []SourceRange{{Start: 0, End: len(src), First: 1, Last: 7}}) {
		t.Fatal(got, err)
	}
}

func TestScopeRangesFallbackAndTouching(t *testing.T) {
	src := []byte("class Container:\n    one = 1\n    two = 2\n    three = 3\n    value = 'needle'\n    five = 5\n    six = 6\n    seven = 7\n    eight = 8\n    nine = 'next'\n")
	got, err := ScopeRanges(t.Context(), "a.py", []string{"next", "needle"}, src)
	if err != nil || len(got) != 1 || got[0].First != 3 || got[0].Last != 10 || got[0].End != len(src) {
		t.Fatalf("unexpected type or unmerged windows: %+v %v", got, err)
	}
	src = []byte("// needle\npackage main\n\nfunc skip(){}\n\n// end\n// needle")
	got, err = ScopeRanges(t.Context(), "a.go", []string{"needle"}, src)
	if err != nil || len(got) != 2 || got[0].First != 1 || got[0].Last != 3 || got[1].First != 5 || got[1].Last != 7 || got[1].End != len(src) {
		t.Fatal(got, err)
	}
}

func TestScopeRangesInvalid(t *testing.T) {
	src := []byte("package app\nfunc order(){}\n")
	for _, names := range [][]string{
		nil, {""}, {"\t "}, {"\xff"}, {"a\rb"}, {"a\nb"}, {"x\x00y"}, {"a", "a"},
		{strings.Repeat("é", 257)}, {"a", "b", "c", "d", "e", "f", "g", "h", "i"},
	} {
		if got, err := ScopeRanges(t.Context(), "a.go", names, src); err == nil || got != nil {
			t.Fatalf("accepted %q: %+v", names, got)
		}
	}
	for _, bad := range []Symbol{
		{Kind: "func", Start: -1, End: 5, First: 1, Last: 1},
		{Kind: "func", Start: 1, End: 5, First: 2, Last: 2},
		{Kind: "component", Start: 0, End: 1, First: 1, Last: 9999},
		{Kind: "func", Start: 0, End: len(src) + 1, First: 1, Last: 2},
	} {
		if got, err := scopeRanges(t.Context(), []string{"order"}, src, []Symbol{bad}); err == nil || got != nil {
			t.Fatalf("accepted corrupt span: %+v", bad)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := ScopeRanges(ctx, "a.go", []string{"missing"}, src); !errors.Is(err, context.Canceled) || got != nil {
		t.Fatal(got, err)
	}
	if got, err := ScopeRanges(t.Context(), "a.txt", []string{"order"}, src); err == nil || got != nil {
		t.Fatal(got, err)
	}
	if got, err := ScopeRanges(t.Context(), "a.go", []string{"order"}, []byte("func order(")); err == nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestScopeRangesManyDeclarationsAndOccurrences(t *testing.T) {
	// A scan of every symbol for every hit would require billions of
	// comparisons. No source should be lost at the usual excerpt limits.
	const count = 20000
	const line = "x x x x x x x x\n"
	data := []byte(strings.Repeat(line, count))
	list := make([]Symbol, count)
	for i := range list {
		list[i] = Symbol{Kind: "func", Name: "x", Start: i * len(line), End: (i+1)*len(line) - 1, First: i + 1, Last: i + 1}
	}
	got, err := scopeRanges(t.Context(), []string{"x"}, data, list)
	if err != nil || !slices.Equal(got, []SourceRange{{Start: 0, End: len(data), First: 1, Last: count}}) {
		t.Fatal(got, err)
	}
}

func TestScopeReferences(t *testing.T) {
	root, store := project(t)
	write(t, root, "a.go", "package app\nfunc order(){\n  println(\"Ω\")\n}\nfunc skip(){}")
	write(t, root, "b.py", "x = 'Ω'\ny = True\nz = 0\nskip = False")
	write(t, root, ".private.go", "invalid Ω")
	write(t, root, "bad.go", "invalid syntax")
	const want = "\"a.go\":2-4\nfunc order(){\n  println(\"Ω\")\n}\n\"b.py\":1-3\nx = 'Ω'\ny = True\nz = 0"
	for range 2 {
		got, err := ScopeReferences(t.Context(), root, "", "Ω", &store, budget)
		if err != nil || got != want {
			t.Fatalf("got %q %v", got, err)
		}
	}
	if got, err := ScopeReferences(t.Context(), root, "go", "Ω", nil, budget); err != nil || got != strings.Split(want, "\n\"b.py\"")[0] {
		t.Fatal(got, err)
	}
	for _, limit := range []condense.Limits{{Chars: 8000, Lines: 7}, {Chars: 10, Lines: 200}} {
		if got, err := ScopeReferences(t.Context(), root, "", "Ω", nil, limit); !errors.Is(err, ErrBudget) || got != "" {
			t.Fatalf("partial result: %q %v", got, err)
		}
	}
	for _, name := range []string{"", "missing", "invalid"} {
		if got, err := ScopeReferences(t.Context(), root, "", name, nil, budget); err == nil || got != "" {
			t.Fatalf("unexpected result for %q: %q, %v", name, got, err)
		}
	}
}

func TestReferenceSizeFeedback(t *testing.T) {
	root, _ := project(t)
	write(t, root, "a.go", "package app\nfunc first(){\n println(\"🌐\")\n}\n")
	write(t, root, "b.go", "package app\nfunc second(){\n println(\"🌐\")\n}\n")
	for _, lookup := range []func(condense.Limits) (string, error){
		func(l condense.Limits) (string, error) {
			return ScopeReferences(t.Context(), root, "go", "🌐", nil, l)
		},
		func(l condense.Limits) (string, error) { return References(t.Context(), root, "go", "🌐", nil, l) },
	} {
		want, err := lookup(condense.Limits{Chars: 8000, Lines: 200})
		if err != nil {
			t.Fatal(err)
		}
		chars, lines := utf8.RuneCountInString(want), strings.Count(want, "\n")+1
		hint := fmt.Sprintf("(need %d chars, %d lines)", chars, lines)
		for _, l := range []condense.Limits{{Chars: 1, Lines: 1}, {Chars: chars - 1, Lines: lines}, {Chars: chars, Lines: lines - 1}} {
			if out, err := lookup(l); out != "" || !errors.Is(err, ErrBudget) || !strings.HasSuffix(err.Error(), hint) {
				t.Fatal(out, err, hint)
			}
		}
		if out, err := lookup(condense.Limits{Chars: chars, Lines: lines}); err != nil || out != want {
			t.Fatal(out, err)
		}
	}
}
