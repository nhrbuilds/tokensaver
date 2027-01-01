package analyze

import (
	"strings"
	"testing"
)

// A bulk-named root the user explicitly listed keeps its contents.
func TestLsRecursiveKeepsNamedBulkRoot(t *testing.T) {
	raw := "vendor:\n" +
		"liba\n" +
		"libb\n" +
		"node_modules\n" +
		"\n" +
		"vendor/liba:\n" +
		"a.go\n" +
		"\n" +
		"vendor/node_modules:\n" +
		"x.js\n" +
		"y.js\n"
	res := reduceLsRecursive([]byte(raw))
	if strings.TrimSpace(res.Text) == "" {
		t.Fatal("refused")
	}
	for _, want := range []string{"liba", "libb", "a.go", "entries collapsed"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("named root content lost %q:\n%s", want, res.Text)
		}
	}
	if strings.Contains(res.Text, "x.js") || strings.Contains(res.Text, "y.js") {
		t.Fatalf("the bulk child should collapse:\n%s", res.Text)
	}
}

func TestTreeKeepsNamedBulkRoot(t *testing.T) {
	raw := "dist\n" +
		"├── app.js\n" +
		"├── node_modules\n" +
		"│   ├── a.js\n" +
		"│   └── b.js\n" +
		"└── index.html\n" +
		"\n" +
		"1 directory, 3 files\n"
	res := reduceTree([]byte(raw))
	if strings.TrimSpace(res.Text) == "" {
		t.Fatal("refused")
	}
	for _, want := range []string{"app.js", "index.html", "entries collapsed"} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("named root content lost %q:\n%s", want, res.Text)
		}
	}
	if strings.Contains(res.Text, "a.js") || strings.Contains(res.Text, "b.js") {
		t.Fatalf("the bulk child should collapse:\n%s", res.Text)
	}
}
