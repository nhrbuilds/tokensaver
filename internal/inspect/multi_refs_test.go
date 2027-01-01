package inspect

import (
	"context"
	"errors"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

func TestMultiReferencesMergesSource(t *testing.T) {
	root, _ := project(t)
	write(t, root, "a.go", "package app\n// Public entry.\nfunc WriteBill(){\n tick()\n a.Bill()\n}\n\n// Bill and WriteBill matter\n")
	write(t, root, "b.go", "package app\nfunc (a A) Bill(){\n println(1)\n}\nfunc skip(){}\nfunc (b B) Bill(){ println(2) }")
	write(t, root, "c.py", "def other():\n    print('WriteBill and Bill')\n")
	write(t, root, "d.go", "not valid Go")
	names := []string{"Bill", "WriteBill"}
	const want = `"a.go":2-6
// Public entry.
func WriteBill(){
 tick()
 a.Bill()
}
"a.go":8-8
// Bill and WriteBill matter
"b.go":2-4
func (a A) Bill(){
 println(1)
}
"b.go":6-6
func (b B) Bill(){ println(2) }
"c.py":2-2
    print('WriteBill and Bill')`
	got, err := MultiReferences(t.Context(), root, names, true, budget)
	if err != nil || got != want {
		t.Fatalf("unexpected source: %v\n%s", err, got)
	}
	got, err = MultiReferences(t.Context(), root, names, false, budget)
	if err != nil || !strings.Contains(got, `"a.go":3-3`) || strings.Contains(got, "tick") ||
		strings.Count(got, "WriteBill") != 3 || strings.Count(got, "Bill") != strings.Count(want, "Bill") {
		t.Fatalf("unexpected literal lines: %v\n%s", err, got)
	}
}

func TestMultiReferencesNestedDeclarations(t *testing.T) {
	root, _ := project(t)
	const body = "class Invoice {\n int totalPrice(){\n  return 17;\n }\n}"
	write(t, root, "Invoice.java", body)
	got, err := MultiReferences(t.Context(), root, []string{"Invoice", "totalPrice"}, true, budget)
	if err != nil || got != "\"Invoice.java\":1-5\n"+body {
		t.Fatalf("nested declaration: %q, %v", got, err)
	}
}

func TestMultiReferencesFailClosed(t *testing.T) {
	root, _ := project(t)
	write(t, root, "a.go", "package app\nfunc readValue(){ println(1) }\n")
	write(t, root, "b.go", "package app\n// displayValue\n")
	names := []string{"readValue", "displayValue"}
	for _, bad := range [][]string{
		nil, {"readValue"}, {"readValue", "readValue"}, {"readValue", "bad name"},
		{"readValue", "missing"}, {"a", "b", "c", "d", "e", "f", "g", "h", "i"},
	} {
		if got, err := MultiReferences(t.Context(), root, bad, false, budget); err == nil || got != "" {
			t.Fatalf("accepted %q: %q, %v", bad, got, err)
		}
	}
	if got, err := MultiReferences(t.Context(), root, names, true, budget); err == nil || got != "" || !strings.Contains(err.Error(), "displayValue") {
		t.Fatalf("comment counted as a declaration: %q, %v", got, err)
	}
	write(t, root, "b.go", "package app\nfunc displayValue(")
	if got, err := MultiReferences(t.Context(), root, names, true, budget); err == nil || got != "" || !strings.Contains(err.Error(), "b.go") {
		t.Fatalf("partial after parse failure: %q, %v", got, err)
	}
	// Navigation only requires literal evidence, even in broken files.
	got, err := MultiReferences(t.Context(), root, names, false, budget)
	if err != nil || !strings.Contains(got, "func displayValue(") {
		t.Fatal(got, err)
	}
	write(t, root, "b.go", "package app\nfunc displayValue(){}\n")
	small := condense.Limits{Chars: 8000, Lines: 3}
	if got, err := MultiReferences(t.Context(), root, names, true, small); got != "" || !errors.Is(err, ErrBudget) {
		t.Fatalf("partial after exceeding budget: %q, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := MultiReferences(ctx, root, names, true, budget); got != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled lookup: %q, %v", got, err)
	}
}
