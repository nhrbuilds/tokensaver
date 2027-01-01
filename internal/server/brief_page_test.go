package server

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
)

func TestPageBriefAndRelated(t *testing.T) {
	for _, q := range []CondenseInput{
		{Op: "brief", Task: "Explain processOrder in queue.go"},
		{Op: "brief", Task: "1. Explain processOrder in queue.go\n2. Explain source.go"},
		{Op: "related", Name: "processOrder"},
	} {
		c := autoFixture(t)
		code := "package example\nfunc processOrder(){\n" + strings.Repeat(" println(\"café\")\n", 55) + "}\n" + strings.Repeat("// unrelated\n", 32)
		putBriefFile(t, c, "queue.go", code)
		full := viewText(t, c, q)
		q.Since = "page"
		if got := viewText(t, c, q); got != full {
			t.Fatal("one page changed the evidence")
		}
		q.MaxLines, q.MaxChars = 12, 360
		q.Since = ""
		if res, _, err := c.condense(t.Context(), q); res != nil || err == nil || !strings.Contains(err.Error(), "since=page") {
			t.Fatal(q, err)
		}
		q.Since = "page"
		var rebuilt strings.Builder
		var first string
		for i := range 60 {
			ev := new(analytics.Event)
			r, _, err := c.condense(analytics.WithEvent(t.Context(), ev), q)
			if err != nil || r == nil || ev.Comparable || ev.Original != 0 || ev.SavedCalls != 0 {
				t.Fatal(i, err, ev)
			}
			page := r.Content[0].(*mcp.TextContent).Text
			head, body, ok := strings.Cut(page, "\n")
			if !ok || body == "" || utf8.RuneCountInString(page) > q.MaxChars || strings.Count(strings.TrimSuffix(page, "\n"), "\n")+1 > q.MaxLines {
				t.Fatal(page)
			}
			rebuilt.WriteString(body)
			if head == "page end" {
				break
			}
			if !strings.HasPrefix(head, "page:") {
				t.Fatal(page)
			}
			if first == "" {
				first = head
			}
			q.Since = head
		}
		if first == "" || rebuilt.String() != full {
			t.Fatal(rebuilt.String())
		}
		q.Since = first
		for _, change := range []func(*CondenseInput){
			func(a *CondenseInput) { a.MaxLines++ },
			func(a *CondenseInput) { a.Since += "x" },
			func(a *CondenseInput) { a.Cache = true },
			func(a *CondenseInput) { a.Task += " " },
		} {
			altered := q
			change(&altered)
			if r, _, err := c.condense(t.Context(), altered); err == nil || r != nil {
				t.Fatal("accepted changed request", altered)
			}
		}
		putBriefFile(t, c, "queue.go", strings.Replace(code, "café", "soda", 1))
		if r, _, err := c.condense(t.Context(), q); err == nil || r != nil {
			t.Fatal("stale evidence accepted")
		}
		c.InspectTools = false
		if r, _, err := c.condense(t.Context(), q); err == nil || r != nil {
			t.Fatal("inspection disabled")
		}
	}
}

func TestPageBriefRefusesPartialEvidence(t *testing.T) {
	c := autoFixture(t)
	q := CondenseInput{Op: "brief", Task: "1. Explain notes.md\n2. Explain private.txt", Since: "page", MaxLines: 4, MaxChars: 200}
	if r, _, err := c.condense(t.Context(), q); r != nil || !errors.Is(err, errSensitive) {
		t.Fatal(r, err)
	}
	putBriefFile(t, c, "huge.txt", strings.Repeat("line\n", 20)+strings.Repeat("q", 500)+"\n")
	q.Task = "Explain huge.txt"
	if r, _, err := c.condense(t.Context(), q); r != nil || err == nil {
		t.Fatal("sent first page with oversized later line")
	}
}
