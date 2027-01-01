package inspect

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestHelperRanges(t *testing.T) {
	data := []byte("package shop\n" +
		"func outside(){ sendEmail() }\n" +
		"func sendEmail(){ server.deliver() }\n" +
		"func placeOrder(){\n sendEmail()\n}\n" +
		"func skipped(){ println(123) }\n" +
		"func (s A) deliver(){ commit() }\n" +
		"func (s B) deliver(){ commit() }\n" +
		"func commit(){ sendEmail(); flush() }\n" +
		"func flush(){}\n" +
		"// placeOrder is the public entry")
	got := HelperRanges(t.Context(), "shop.go", []string{"placeOrder"}, data)
	if len(got) != 3 || got[0].First != 3 || got[0].Last != 6 ||
		got[1].First != 8 || got[1].Last != 10 || got[2].First != 12 || got[2].End != len(data) {
		t.Fatalf("unexpected helper ranges: %+v", got)
	}
	// An explicit second entry starts at depth zero, even if also reachable
	// at depth three. All literal mentions of both entries should be kept.
	got = HelperRanges(t.Context(), "shop.go", []string{"placeOrder", "commit"}, data)
	if len(got) != 2 || got[1].First != 8 || got[1].Last != 12 {
		t.Fatalf("missing helper of second entry: %+v", got)
	}
}

func TestHelperRangesComponent(t *testing.T) {
	data := []byte("function Order(){return <Receipt/>}\nfunction skip(){}\nfunction Receipt(){return <div/>}")
	got := HelperRanges(t.Context(), "shop.tsx", []string{"Order"}, data)
	if len(got) != 2 || got[0].First != 1 || got[1].First != 3 {
		t.Fatalf("missing component: %+v", got)
	}
}

func TestHelperRangesGoHeader(t *testing.T) {
	const body = "func helper(){}\nfunc skip(){}\nfunc entry(){helper()}\n"
	const prefix = "package shop\nconst fee = 2\n"
	for _, tc := range []struct {
		name, header string
		include      bool
	}{
		{"bindings", "package shop\nimport (\n e \"errors\"\n)\nvar ErrInvalid = e.New(\"bad\")\n", true},
		{"import", "package shop\nimport _ \"fmt\"\n", true},
		{"variable", "package shop\nvar enabled = true\n", true},
		{"comment only", "package shop\n// import var const\n\n", false},
		{"earlier function", prefix + "func other(){}\n", false},
		{"earlier type", prefix + "type Item struct{}\n", false},
		{"24 lines", prefix + strings.Repeat("\n", 22), true},
		{"25 lines", prefix + strings.Repeat("\n", 23), false},
		{"512 bytes", prefix + "//" + strings.Repeat("x", 508-len(prefix)) + "\n\n", true},
		{"513 bytes", prefix + "//" + strings.Repeat("x", 509-len(prefix)) + "\n\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := HelperRanges(t.Context(), "shop.go", []string{"entry"}, []byte(tc.header+body))
			start := len(tc.header)
			if tc.include {
				start = 0
			}
			if len(got) != 2 || got[0].Start != start || got[0].End != len(tc.header+"func helper(){}\n") {
				t.Fatalf("unexpected header ranges: %+v", got)
			}
		})
	}
}

func TestHelperRangesFallback(t *testing.T) {
	data := []byte("package app\nconst count = 1\nfunc buy(){ /* absent */ }\n")
	for _, names := range [][]string{nil, {"buy", "absent"}, {"count"}, {"buy", "count"}, {"buy()"}} {
		if got := HelperRanges(t.Context(), "app.go", names, data); got != nil {
			t.Fatalf("unexpected ranges for %q: %+v", names, got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := HelperRanges(ctx, "app.go", []string{"buy"}, data); got != nil {
		t.Fatal(got)
	}
	if got := HelperRanges(t.Context(), "app.go", []string{"buy"}, []byte("package app\nfunc buy(")); got != nil {
		t.Fatal(got)
	}
	var body strings.Builder
	body.WriteString("package app\nfunc buy(){\n")
	for i := range 256 {
		fmt.Fprintf(&body, "f%d()\n", i)
	}
	body.WriteString("}")
	if got := HelperRanges(t.Context(), "app.go", []string{"buy"}, []byte(body.String())); got != nil {
		t.Fatal(got)
	}
}
