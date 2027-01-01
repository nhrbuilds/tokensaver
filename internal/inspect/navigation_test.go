package inspect

import (
	"errors"
	"strings"
	"testing"
	"tokensaver/internal/condense"
)

func TestReferences(t *testing.T) {
	root, store := project(t)
	for path, body := range map[string]string{
		"a.go":        "package example\nfunc Price() int { return 2 }\nfunc Bill() int { return Price()+Price() }\n// Price is documented\n",
		"b.py":        "def checkout():\n    return Price()\n",
		".private.go": "not valid Price",
	} {
		if err := root.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	get := func(language string, l condense.Limits) (string, error) {
		return References(t.Context(), root, language, "Price", &store, l)
	}
	text, err := get("", budget)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`"a.go":2 in "Price"[2-2]`, `"a.go":3 in "Bill"[3-3]: func Bill() int { return Price()+Price() }`, `"a.go":4: // Price`, `"b.py":2 in "checkout"`} {
		if !strings.Contains(text, part) {
			t.Fatalf("missing %s in %s", part, text)
		}
	}
	if strings.Count(text, "\n") != 3 {
		t.Fatal(text)
	}
	if got, err := get("go", condense.Limits{Chars: 300, Lines: 2}); got != "" || !errors.Is(err, ErrBudget) {
		t.Fatalf("partial result %s %v", got, err)
	}
	if err := root.WriteFile("a.go", []byte("package example\nfunc Wrap() int { return Price() }"), 0600); err != nil {
		t.Fatal(err)
	}
	text, err = get("go", budget)
	if err != nil || strings.Contains(text, "Bill") || strings.Contains(text, "checkout") || !strings.Contains(text, "Wrap") {
		t.Fatal(text, err)
	}
	if _, err = get("unknown", budget); err == nil {
		t.Fatal("invalid language accepted")
	}
	if _, err = References(t.Context(), root, "", "", nil, budget); err == nil {
		t.Fatal("empty query")
	}
}

func TestJSONPointer(t *testing.T) {
	root, _ := project(t)
	const doc = `{"a/b":{"x~y":[null, 1234567890123456789123, {"key" : "\u263A"}]}, "":"empty","~1":true,"num":1.200e-03}`
	if err := root.WriteFile("a", []byte(doc), 0600); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"/a~1b/x~0y/0": "null", "/a~1b/x~0y/1": "1234567890123456789123", "/a~1b/x~0y/2": `{"key" : "\u263A"}`, "/": `"empty"`, "/~01": "true", "/num": "1.200e-03"} {
		text, n, err := JSONValue(t.Context(), root, "a", p, budget)
		if err != nil || text != want || n != int64(len(doc)) {
			t.Errorf("%s %s %d %v", p, text, n, err)
		}
	}
	for _, p := range []string{"", "no", "/~~01", "/a~1b/x~0y/01", "/a~1b/x~0y/4", "/num/0", "/missing"} {
		if text, _, err := JSONValue(t.Context(), root, "a", p, budget); err == nil || text != "" {
			t.Errorf("unexpected match %q %s", p, text)
		}
	}
	if _, _, err := JSONValue(t.Context(), root, "a", "/num", condense.Limits{Chars: 2, Lines: 1}); !errors.Is(err, ErrBudget) {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"x":1,"\u0078":2}`, `{"x":1} trailing`} {
		if err := root.WriteFile("a", []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := JSONValue(t.Context(), root, "a", "/x", budget); err == nil {
			t.Fatal(bad)
		}
	}
	if _, _, err := JSONValue(t.Context(), root, "../outside", "/x", budget); err == nil {
		t.Fatal("root escape")
	}
}

func TestReferencesRetainLocations(t *testing.T) {
	root, _ := project(t)
	write(t, root, "a.go", "package a\nfunc First(){\n hit()\n\n hit()\n}\nfunc Second(){ hit() }\n")
	write(t, root, "b.go", "package a\nfunc First(){ hit() }\n")
	got, err := References(t.Context(), root, "go", "hit", nil, budget)
	want := "\"a.go\":3 in \"First\"[2-6]:  hit()\n  5:  hit()\n\"a.go\":7 in \"Second\"[7-7]: func Second(){ hit() }\n\"b.go\":2 in \"First\"[2-2]: func First(){ hit() }"
	if err != nil || got != want {
		t.Fatalf("%q %v", got, err)
	}
}
