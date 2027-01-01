package guard

import (
	"strings"
	"testing"
)

func TestSearchExpansion(t *testing.T) {
	const source = "src/app.go:1:foo:bar\nsrc/app.go:3:foo:bar\nsrc/app.go:4:ERROR bad\nother.ts:1:\n"
	const valid = SearchHeader + "src/app.go\n1,3:foo:bar\n4:ERROR bad\nother.ts\n1:"
	for _, view := range []string{valid, valid + "\n"} {
		if !SameSearch([]byte(source), []byte(view)) || Hides([]byte(source), []byte(view)) {
			t.Fatal(view)
		}
	}
	for _, view := range []string{
		"", SearchHeader, SearchHeader + "1:foo:bar", valid + "\nunused.py", valid + "\n\n",
		strings.Replace(valid, "src/app.go", "other.ts", 1),
		strings.Replace(valid, "1,3", "3,1", 1),
		strings.Replace(valid, "1,3", "1,,3", 1),
		strings.Replace(valid, "1,3", "1-3", 1),
		strings.Replace(valid, "1,3", "1", 1),
		strings.Replace(valid, "foo:bar", "foo", 1),
		strings.Replace(valid, "4:ERROR bad\n", "", 1),
		strings.Replace(valid, "other.ts", "other.ts\nother.ts", 1),
	} {
		if SameSearch([]byte(source), []byte(view)) || !Hides([]byte(source), []byte(view)) {
			t.Fatal("accepted", view)
		}
	}
}
