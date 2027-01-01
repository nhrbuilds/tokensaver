package inspect

import (
	"context"
	"strings"
	"testing"
)

func TestDeclarationRangesAcrossLanguages(t *testing.T) {
	cases := map[string]string{
		"razor": "example.razor", "python": "a.py", "ruby": "a.rb", "php": "a.php", "rust": "a.rs", "cpp": "a.cpp",
		"c": "a.c", "dart": "a.dart", "javascript": "a.jsx", "typescript": "a.ts", "tsx": "a.tsx", "kotlin": "a.kt", "lua": "a.lua",
		"bash": "a.sh", "swift": "a.swift", "c_sharp": "a.cs", "java": "a.java", "vue": "a.vue", "blade": "a.blade.php",
	}
	if len(cases) != len(samples) {
		t.Fatalf("missing fixture for an indexed language")
	}
	for lang, path := range cases {
		t.Run(lang, func(t *testing.T) {
			name := "load"
			switch lang {
			case "c_sharp", "razor":
				name = "Load"
			case "tsx":
				name = "App"
			}
			data := []byte(samples[lang])
			ranges := DeclarationRanges(t.Context(), path, []string{name}, data)
			if len(ranges) == 0 {
				t.Fatal("missing range")
			}
			var got strings.Builder
			prev := 0
			for _, r := range ranges {
				if r.First <= prev || r.Last < r.First || r.Start >= r.End || r.End > len(data) {
					t.Fatalf("invalid range: %+v", r)
				}
				prev = r.Last
				got.Write(data[r.Start:r.End])
			}
			if strings.Count(got.String(), name) != strings.Count(samples[lang], name) || !strings.Contains(got.String(), name) {
				t.Fatal(got.String())
			}
		})
	}
}

func TestFocusAllDeclarationsAndReferences(t *testing.T) {
	data := []byte("package bank\r\n// débit\r\nfunc (a A) debit(v int) int {\r\n return v+1\r\n}\r\n\r\nfunc (b B) debit() {}\r\n\r\n// debit twice\r\nfunc check(){ debit(); debit() }\r\nfunc untouched(){}")
	ranges := DeclarationRanges(t.Context(), "a.go", []string{"debit"}, data)
	if len(ranges) != 3 || ranges[0].First != 2 || ranges[0].Last != 5 || ranges[1].First != 7 || ranges[2].Last != 10 {
		t.Fatalf("%+v", ranges)
	}
	first := string(data[ranges[0].Start:ranges[0].End])
	if first != "// débit\r\nfunc (a A) debit(v int) int {\r\n return v+1\r\n}\r\n" {
		t.Fatalf("%q", first)
	}
	ranges = DeclarationRanges(t.Context(), "a.go", []string{"debit", "untouched"}, data)
	if len(ranges) != 3 || ranges[2].Last != 11 || ranges[2].End != len(data) {
		t.Fatal(ranges)
	}
	for _, names := range [][]string{nil, {"debit", "missing"}, {"twice"}, {""}} {
		if got := DeclarationRanges(t.Context(), "a.go", names, data); got != nil {
			t.Fatal(got)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := DeclarationRanges(ctx, "a.go", []string{"debit"}, data); got != nil {
		t.Fatal(got)
	}
	if got := DeclarationRanges(t.Context(), "a.go", []string{"debit"}, []byte("func debit(")); got != nil {
		t.Fatal(got)
	}
}
