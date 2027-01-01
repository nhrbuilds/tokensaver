package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/inspect"
)

func TestLocateResults(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "a.ts", "aa aa\nbb aa\naa bb\n.\naa")
	putBriefFile(t, c, "b.ts", "bb")
	a := CondenseInput{Op: "locate", Args: []string{"aa", "bb", "z"}, Language: "ts"}
	header := "\n1 \"aa\": files=1 lines=4\n2 \"bb\": files=2 lines=3\n3 \"z\": files=0 lines=0"
	if got := viewText(t, c, a); got != "Indexed source · matching lines (1-based)"+header+"\n\"a.ts\" 1:1-3,5 2:2-3\n\"b.ts\" 2:1" {
		t.Fatal(got)
	}
	a.Name = "counts"
	if got := viewText(t, c, a); got != "Indexed source · matching line counts"+header+"\n\"a.ts\" 1:4 2:2\n\"b.ts\" 2:1" {
		t.Fatal(got)
	}
	a.Name = "summary"
	if got := viewText(t, c, a); got != "Indexed source · matching line totals"+header+"\nFiles containing all terms (0)" {
		t.Fatal(got)
	}
	a.Args = a.Args[:2]
	if got := viewText(t, c, a); !strings.HasSuffix(got, "Files containing all terms (1)\n\"a.ts\"") {
		t.Fatal(got)
	}
	a.Since = "view"
	tag, _, _ := strings.Cut(viewText(t, c, a), "\n")
	a.Since = tag
	if got := viewText(t, c, a); got != "view unchanged\n" {
		t.Fatal(got)
	}
	a = CondenseInput{Op: "locate", Match: "neverhere"}
	if got := viewText(t, c, a); !strings.HasSuffix(got, "files=0 lines=0") {
		t.Fatal(got)
	}
}

func TestLocateWindows(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "z.py", "!!界aaabé!!---xxxaaaxxx\naba\n")
	k := 1
	a := CondenseInput{Op: "locate", Name: "deps-columns", Args: []string{"aa", "ab"}, Language: "python", Context: &k}
	got := viewText(t, c, a)
	if !strings.Contains(got, "+ dependencies/builds") || !strings.HasSuffix(got, "\n\"z.py\"\n1 B3-11/25:界aaabé\n1 B19-23/25:xaaax\n2:aba") {
		t.Fatal(got)
	}
	for _, bad := range []string{"aa password=sample-value-for-unit-test", "aa\x1b", "aa\u202e"} {
		putBriefFile(t, c, "z.py", bad)
		if text, err := c.locateResult(t.Context(), a); err == nil || text != "" {
			t.Fatal(text, err)
		}
	}
}

func TestLocatePage(t *testing.T) {
	c := autoFixture(t)
	for i := range 6 {
		putBriefFile(t, c, fmt.Sprintf("s%d.go", i), "x")
	}
	a := CondenseInput{Op: "locate", Match: "x", Language: "go"}
	want := viewText(t, c, a)
	c.Limits.Lines = 4
	if got, err := c.locateResult(t.Context(), a); got != "" || !errors.Is(err, inspect.ErrBudget) {
		t.Fatal(got, err)
	}
	a.Since = "page"
	var combined, cursor string
	for range 8 {
		tag, text, found := strings.Cut(viewText(t, c, a), "\n")
		if !found {
			t.Fatal(tag)
		}
		combined += text
		if tag == "page end" {
			break
		}
		if !strings.HasPrefix(tag, "page:") {
			t.Fatal(tag)
		}
		a.Since = tag
		cursor = tag
	}
	if combined != want || cursor == "" {
		t.Fatal(combined, want)
	}
	a.Since = cursor
	a.Name = "deps"
	if _, err := c.locateResult(t.Context(), a); err == nil {
		t.Fatal("scope changed")
	}
	a.Name = ""
	putBriefFile(t, c, "s0.go", "y")
	if got, err := c.locateResult(t.Context(), a); err == nil || got != "" {
		t.Fatal("stale", got)
	}
}

func TestLocateValidation(t *testing.T) {
	c := autoFixture(t)
	zero := 0
	for _, a := range []CondenseInput{{}, {Match: "x", Args: []string{"y"}}, {Args: []string{"x", "x"}}, {Match: " "}, {Match: "x", Name: "deps-"}, {Match: "x", Name: "counts", Context: &zero}, {Match: "x", Name: "columns"}, {Match: "x", Source: true}, {Match: "x", Language: "unknown"}, {Match: "x", Cache: true}, {Match: "x", Path: "../"}} {
		if got, err := c.locateResult(t.Context(), a); err == nil || got != "" {
			t.Errorf("accepted %+v", a)
		}
	}
	c.InspectTools = false
	if _, err := c.locateResult(t.Context(), CondenseInput{Match: "x"}); err == nil {
		t.Fatal("allowed without inspect")
	}
}

func TestLocateGroup(t *testing.T) {
	c := autoFixture(t)
	for _, path := range []string{"directory/long/a.ts", "directory/long/b.ts", "directory/long/c d.ts", "directory/more/d.ts"} {
		putBriefFile(t, c, path, "abc")
	}
	a := CondenseInput{Op: "locate", Match: "abc", Language: "ts", Since: "page"}
	got := viewText(t, c, a)
	if !strings.HasSuffix(got, "\nin \"directory/long/\" \"a.ts\":1 \"b.ts\":1 \"c d.ts\":1\n\"directory/more/d.ts\":1") {
		t.Fatal(got)
	}
	a.MaxChars = 200
	if got := viewText(t, c, a); !strings.Contains(got, "\"directory/long/b.ts\":1") {
		t.Fatal(got)
	}
}

func TestLocateRejectsIncompleteScan(t *testing.T) {
	c := autoFixture(t)
	for _, bad := range []string{"\xff", "\x00", strings.Repeat("x", 2<<20+1)} {
		putBriefFile(t, c, "z.go", bad)
		for _, mode := range []string{"", "summary", "counts", "columns"} {
			a := CondenseInput{Match: "placeOrder", Name: mode, Since: "page"}
			radius := 12
			if mode == "columns" {
				a.Context = &radius
			}
			if got, err := c.locateResult(t.Context(), a); got != "" || err == nil {
				t.Fatalf("partial result %q, %v", got, err)
			}
		}
	}
}
