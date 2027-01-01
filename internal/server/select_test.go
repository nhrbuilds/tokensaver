package server

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/inspect"
)

func TestSelectMulti(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	first, last := 1, 2
	a := CondenseInput{Op: "select", Path: "source.go", Args: []string{"sendEmail", "missing"}, Source: true, StartLine: &first, EndLine: &last}
	want := "\"source.go\"\nno match for literal [2]\nL1-2\npackage main\nfunc placeOrder(){sendEmail()}\n"
	if got := viewText(t, c, a); got != want {
		t.Fatal(got)
	}
	b := CondenseInput{Op: "select", Source: true, Files: []CondenseFile{
		{Path: "source.go", Match: "sendEmail"},
		{Path: "notes.md", StartLine: &first, EndLine: &last},
		{Path: "source.go", Match: "missing"},
		{Path: "source.go", StartLine: &first, EndLine: &last},
	}}
	e := new(analytics.Event)
	result, err := c.Select(analytics.WithEvent(t.Context(), e), b.Files, true)
	if err != nil || result != want+"\"notes.md\"\nL1-2\nword\nword\n" || e.Original != int64(len(result)) || !e.Comparable || e.SavedCalls != 1 || result != viewText(t, c, b) {
		t.Fatal(result, err, e)
	}
	a.Since = "page"
	if got := viewText(t, c, a); got != want {
		t.Fatal(got)
	}
	a.Since = "view"
	tag, body, ok := strings.Cut(viewText(t, c, a), "\n")
	if !ok || body != want || !validView(tag) {
		t.Fatal(tag, body)
	}
	a.Since = tag
	if got := viewText(t, c, a); got != "view unchanged\n" {
		t.Fatal(got)
	}
	c.NoCache = false
	c.Store = cache.Store{Dir: filepath.Join(t.TempDir(), "hashes"), TTL: time.Minute}
	a.Since = "delta"
	tag, body, ok = strings.Cut(viewText(t, c, a), " full\n")
	if !ok || body != want {
		t.Fatal(tag, body)
	}
	a.Since = tag
	if got := viewText(t, c, a); got != "delta unchanged\n" {
		t.Fatal(got)
	}
}

func TestSelectErrors(t *testing.T) {
	c := autoFixture(t)
	first, last := 1, 3
	on := true
	putBriefFile(t, c, "data.go", "package app\nfunc x(){\n// password=sample-value-for-unit-test\n}\n")
	for _, q := range []CondenseInput{
		{Path: "source.go", StartLine: &first, EndLine: &last},
		{Path: "source.go", StartLine: &first},
		{Path: "source.go", Match: "x", Args: []string{"y"}},
		{Path: "notes.md", Match: "word", StripNoise: &on},
		{Path: "notes.md", Match: "word", Cache: true},
		{Path: "notes.md", Match: "word", Files: []CondenseFile{{Path: "notes.md", Match: "word"}}},
		{Path: "notes.md", StartLine: &first, EndLine: &last, Source: true},
		{Path: "source.go", Match: "placeOrder", Source: true, Context: &first},
		{Files: []CondenseFile{{Path: "notes.md", Match: "word"}, {Path: "notes.md", Match: "x", Context: &first}}},
		{Files: []CondenseFile{{Path: "notes.md", Match: "word"}, {Path: "../out", Match: "x"}}},
		{Path: "invalid.txt", Match: "x"},
		{Path: "data.go", Match: "func x", Source: true, Since: "page"},
	} {
		q.Op = "select"
		if r, _, err := c.condense(t.Context(), q); err == nil || r != nil || q.Path == "data.go" && !errors.Is(err, errSensitive) {
			t.Fatal(q, r, err)
		}
	}
	for _, batch := range []bool{true, false} {
		c.BatchOnly = batch
		c.InspectTools = batch
		if r, _, err := c.condense(t.Context(), CondenseInput{Op: "select", Path: "notes.md", Match: "word", Since: "page"}); r != nil || err == nil {
			t.Fatal(r, err)
		}
	}
}

func TestSelectionPaging(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	body := strings.Repeat("αβ\r\n", 19) + "αβ"
	putBriefFile(t, c, "log.txt", body)
	a := CondenseInput{Op: "select", Path: "log.txt", Args: []string{"α", "β"}}
	complete := viewText(t, c, a)
	if complete != "\"log.txt\"\nL1-20 (no final LF)\n"+body+"\n" {
		t.Fatal(complete)
	}
	a.MaxLines = 6
	a.MaxChars = 95
	if r, _, err := c.condense(t.Context(), a); r != nil || !errors.Is(err, inspect.ErrBudget) || !strings.Contains(err.Error(), "since=page") {
		t.Fatal(r, err)
	}
	a.Since = "page"
	var first string
	var got strings.Builder
	limits, err := c.limitsFor(Options{MaxChars: a.MaxChars, MaxLines: a.MaxLines})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		event := new(analytics.Event)
		if _, _, err := c.condense(analytics.WithEvent(t.Context(), event), a); err != nil || event.Comparable || event.Original != 0 || event.SavedCalls != 0 {
			t.Fatal(event, err)
		}
		page := viewText(t, c, a)
		head, chunk, ok := strings.Cut(page, "\n")
		if !ok || chunk == "" || !fits(page, limits) || !strings.HasSuffix(chunk, "\n") {
			t.Fatal(page)
		}
		got.WriteString(chunk)
		if head == "page end" {
			break
		}
		if !strings.HasPrefix(head, "page:") || a.Since == head {
			t.Fatal(head)
		}
		if i == 0 {
			first = head
		}
		a.Since = head
	}
	if got.String() != complete {
		t.Fatal(got.String())
	}
	a.Since = first
	checkStale := func(cfg Config, q CondenseInput) {
		t.Helper()
		if r, _, err := cfg.condense(t.Context(), q); r != nil || err == nil || !strings.Contains(err.Error(), "stale") {
			t.Fatal(r, err)
		}
	}
	other := autoFixture(t)
	putBriefFile(t, other, "log.txt", body)
	checkStale(other, a)
	b := a
	b.Args = []string{"α"}
	checkStale(c, b)
	b = a
	b.MaxLines++
	checkStale(c, b)
	b = a
	b.Since += "x"
	checkStale(c, b)
	putBriefFile(t, c, "log.txt", body+"!")
	checkStale(c, a)
	putBriefFile(t, c, "log.txt", strings.Repeat("α", 180)+"\n")
	a.Since = "page"
	if r, _, err := c.condense(t.Context(), a); r != nil || !errors.Is(err, inspect.ErrBudget) {
		t.Fatal(err, r)
	}
}

func TestSelectExcept(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "app.log", "ok 0\nok 1\nWARNING ok 2\nok 3\nok 4\ncustom exit")
	q := CondenseInput{Op: "except", Path: "app.log", Match: ".*ok [0-9]+", Args: []string{"ok 1"}}
	want := "\"app.log\" excluded 3/6 lines\nL2-3\nok 1\nWARNING ok 2\nL6 (no final LF)\ncustom exit\n"
	if got := viewText(t, c, q); got != want {
		t.Fatal(got)
	}
	q.Since = "view"
	tag, body, _ := strings.Cut(viewText(t, c, q), "\n")
	if body != want {
		t.Fatal(body)
	}
	q.Since = tag
	if got := viewText(t, c, q); got != "view unchanged\n" {
		t.Fatal(got)
	}
	q.Since = "page"
	q.MaxLines = 4
	page := viewText(t, c, q)
	q.Since, _, _ = strings.Cut(page, "\n")
	if !strings.HasPrefix(q.Since, "page:") {
		t.Fatal(page)
	}
	q.Match = "ok [0-9]+"
	if got, _, err := c.condense(t.Context(), q); err == nil || got != nil {
		t.Fatal("cursor escaped query")
	}
	for _, bad := range []CondenseInput{
		{Path: "app.log"}, {Path: "../app.log", Match: "ok"}, {Path: "app.log", Match: "ok", Source: true},
		{Path: "app.log", Match: "ok", Args: []string{"absent"}}, {Path: "app.log", Match: "ok", Cache: true},
		{Path: "app.log", Match: "ok", MaxLines: 1}, {Path: "app.log", Match: "ok", Files: []CondenseFile{{Path: "app.log"}}},
	} {
		bad.Op = "except"
		if got, _, err := c.condense(t.Context(), bad); err == nil || got != nil {
			t.Error(bad)
		}
	}
	q = CondenseInput{Op: "except", Path: "app.log", Match: "ok [0-9]+"}
	if got := viewText(t, c, q); !strings.Contains(got, "excluded 4/6 lines") {
		t.Fatal(got)
	}
	c.InspectTools = false
	if got, _, err := c.condense(t.Context(), q); err == nil || got != nil {
		t.Fatal("ignored inspect flag")
	}
}

func TestSelectDuplicates(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "list", "0001\r\n0002\n0003\n0001\n0004\n0005\nERROR missing")
	q := CondenseInput{Op: "select", Name: "duplicates", Path: "list"}
	want := "\"list\" repeated nonblank lines + diagnostics, context 0 (3/7 lines shown)\nL1-1\n0001\r\nL4-4\n0001\nL7-7 (no final LF)\nERROR missing\n"
	if got := viewText(t, c, q); got != want {
		t.Fatal(got)
	}
	for _, bad := range []CondenseInput{{Cache: true}, {Source: true}, {Match: "0001"}, {Args: []string{"0001"}}, {MaxLines: 2}, {Diagnostics: true}, {Files: []CondenseFile{{Path: "list"}}}} {
		bad.Op, bad.Name, bad.Path = "select", "duplicates", "list"
		if result, _, err := c.condense(t.Context(), bad); err == nil || result != nil {
			t.Fatal(bad)
		}
	}
	q.Since = "view"
	tag, text, _ := strings.Cut(viewText(t, c, q), "\n")
	if text != want || !strings.HasPrefix(tag, "view:") {
		t.Fatal(text)
	}
	q.Since = tag
	if got := viewText(t, c, q); got != "view unchanged\n" {
		t.Fatal(got)
	}
	q.Since = "page"
	q.MaxLines = 5
	first := viewText(t, c, q)
	cursor, prefix, _ := strings.Cut(first, "\n")
	q.Since = cursor
	if !strings.HasPrefix(cursor, "page:") || prefix+strings.TrimPrefix(viewText(t, c, q), "page end\n") != want {
		t.Fatal(first)
	}
	radius := 1
	q.Context = &radius
	if result, _, err := c.condense(t.Context(), q); err == nil || result != nil {
		t.Fatal("stale page")
	}
	c.InspectTools = false
	q.Since = ""
	q.MaxLines = 200
	if result, _, err := c.condense(t.Context(), q); err == nil || result != nil {
		t.Fatal("requires inspect")
	}
}

func TestExceptContextGuidance(t *testing.T) {
	c := autoFixture(t)
	n := 4
	q := CondenseInput{Op: "except", Path: "bundle.js", Match: "shipment", Context: &n}
	for _, since := range []string{"", "page"} {
		q.Since = since
		r, _, err := c.condense(t.Context(), q)
		if r != nil || err == nil || !strings.Contains(err.Error(), "except excludes") || !strings.Contains(err.Error(), columnHint) {
			t.Fatalf("since %q: %v %v", since, r, err)
		}
	}
}
