package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/inspect"
)

func TestSelectColumns(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	radius := 1
	q := CondenseInput{Op: "select", Name: "columns", Path: "bundle.js", Context: &radius, Args: []string{"xy", "missing"}}
	pad := strings.Repeat(".", 11000)
	data := "ignore\r\n" + pad + "😀xyδ...xy!\r\nxy."
	putBriefFile(t, c, q.Path, data)
	want := "\"bundle.js\" excerpts ±1 chars, 1-based line and byte ranges/line bytes\nno match for literal [2]\nL2 B11001-11008/11014: 😀xyδ\nL2 B11011-11014/11014: .xy!\nL3 B1-3/3: xy.\n"
	if got := viewText(t, c, q); got != want {
		t.Fatalf("got %q", got)
	}
	q.Since = "view"
	tag, body, ok := strings.Cut(viewText(t, c, q), "\n")
	if !ok || !validView(tag) || body != want {
		t.Fatal(tag, body)
	}
	q.Since = tag
	if got := viewText(t, c, q); got != "view unchanged\n" {
		t.Fatal(got)
	}
	putBriefFile(t, c, q.Path, strings.ReplaceAll(data, "δ", "ε"))
	if got := viewText(t, c, q); !strings.Contains(got, "😀xyε") || strings.HasPrefix(got, tag) {
		t.Fatal(got)
	}
	normal := CondenseInput{Op: "select", Path: q.Path, Args: q.Args}
	if r, _, err := c.condense(t.Context(), normal); r != nil || !errors.Is(err, inspect.ErrBudget) {
		t.Fatal(r, err)
	}
	q.Since = ""
	q.Args = []string{"not-present"}
	if got := viewText(t, c, q); !strings.HasSuffix(got, "no match for literal [1]\n") {
		t.Fatal(got)
	}
}

func TestSelectColumnsPages(t *testing.T) {
	c := autoFixture(t)
	radius := 32
	q := CondenseInput{Op: "select", Name: "columns", Path: "bundle.js", Context: &radius, Match: "find"}
	data := strings.Repeat(strings.Repeat(".", 100)+"find", 18)
	putBriefFile(t, c, q.Path, data)
	want := viewText(t, c, q)
	q.MaxChars = 200
	if r, _, err := c.condense(t.Context(), q); r != nil || !errors.Is(err, inspect.ErrBudget) || !strings.Contains(err.Error(), "since=page") {
		t.Fatal(r, err)
	}
	q.Since = "page"
	var got strings.Builder
	var first string
	for i := 0; i < 30; i++ {
		header, body, ok := strings.Cut(viewText(t, c, q), "\n")
		if !ok || body == "" {
			t.Fatal(header)
		}
		got.WriteString(body)
		if header == "page end" {
			break
		}
		if !strings.HasPrefix(header, "page:") || header == q.Since {
			t.Fatal(header)
		}
		if i == 0 {
			first = header
		}
		q.Since = header
	}
	if got.String() != want || first == "" {
		t.Fatal(got.String())
	}
	q.Since = first
	putBriefFile(t, c, q.Path, data+"!")
	if r, _, err := c.condense(t.Context(), q); r != nil || err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatal(r, err)
	}
}

func TestSelectColumnsRejects(t *testing.T) {
	c := autoFixture(t)
	one, zero := 1, 0
	for _, q := range []CondenseInput{
		{Path: "notes.md", Match: "word"}, {Path: "notes.md", Context: &zero, Match: "word"},
		{Path: "notes.md", Context: &one}, {Path: "notes.md", Context: &one, Match: "word", Args: []string{"x"}},
		{Path: "notes.md", Context: &one, Match: "word", Source: true}, {Path: "notes.md", Context: &one, Match: "word", StartLine: &one, EndLine: &one},
		{Path: "notes.md", Context: &one, Match: "word", Files: []CondenseFile{{Path: "notes.md"}}},
		{Path: "notes.md", Context: &one, Match: "word", Cache: true}, {Path: "notes.md", Context: &one, Match: "word", Diagnostics: true},
		{Path: "../notes.md", Context: &one, Match: "word"},
	} {
		q.Op, q.Name = "select", "columns"
		if r, _, err := c.condense(t.Context(), q); r != nil || err == nil {
			t.Fatal(q, r, err)
		}
	}
	putBriefFile(t, c, "bundle.js", "find"+strings.Repeat(".", 300)+" password=sample-value-for-unit-test\n")
	q := CondenseInput{Op: "select", Name: "columns", Context: &one, Match: "find", Path: "bundle.js", Since: "page"}
	if r, _, err := c.condense(t.Context(), q); r != nil || !errors.Is(err, errSensitive) {
		t.Fatal(r, err)
	}
}

func TestColumnHintAfterOversizedRead(t *testing.T) {
	c := autoFixture(t)
	c.Quiet = true
	putBriefFile(t, c, "bundle.js", "marker"+strings.Repeat("x", 10000)+"\n")
	one := 1
	for _, a := range []CondenseInput{
		{Op: "read", Path: "bundle.js"},
		{Op: "read", Path: "bundle.js", Match: "marker"},
		{Op: "read", Path: "bundle.js", StartLine: &one, EndLine: &one},
		{Op: "select", Path: "bundle.js", Match: "marker"},
	} {
		result, _, err := c.condense(t.Context(), a)
		var msg string
		if err != nil {
			msg = err.Error()
		} else if result.IsError {
			msg = result.Content[0].(*mcp.TextContent).Text
		}
		if !strings.Contains(msg, columnHint) || strings.Contains(msg, "marker") || strings.Contains(msg, "xxxx") {
			t.Fatal(a, msg)
		}
	}
	for _, op := range []string{"read", "select"} {
		a := CondenseInput{Op: op, Path: "notes.md", MaxLines: 1, Match: "word"}
		result, _, err := c.condense(t.Context(), a)
		if err != nil && strings.Contains(err.Error(), columnHint) || err == nil && strings.Contains(result.Content[0].(*mcp.TextContent).Text, columnHint) {
			t.Fatal(a, err)
		}
	}
	c.InspectTools = false
	r, _, err := c.condense(t.Context(), CondenseInput{Op: "read", Path: "bundle.js", Match: "marker"})
	if err != nil || !r.IsError || strings.Contains(r.Content[0].(*mcp.TextContent).Text, "columns") {
		t.Fatal(r, err)
	}
}
