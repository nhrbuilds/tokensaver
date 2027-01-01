package server

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

func TestExactRangeRead(t *testing.T) {
	c := Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 80, Lines: 3}}
	if err := os.WriteFile(c.Root+"/text", []byte(strings.Repeat("x", 66000)+"\n界  \r\nend"), 0600); err != nil {
		t.Fatal(err)
	}
	a, b, z := 2, 3, 0
	read := CondenseInput{Op: "read", Path: "text", StartLine: &a, EndLine: &b}
	batch := CondenseInput{Op: "batch", Files: []CondenseFile{{Path: "text", StartLine: &a, EndLine: &b}}}
	for _, in := range []CondenseInput{read, batch} {
		r, _, err := c.condense(t.Context(), in)
		if err != nil || r.IsError || r.Content[0].(*mcp.TextContent).Text != "2: 界  \r\n3: end" {
			t.Fatalf("%v %v", r, err)
		}
	}
	for _, change := range []func(*CondenseInput){
		func(in *CondenseInput) { in.StartLine = nil }, func(in *CondenseInput) { in.StartLine = &z },
		func(in *CondenseInput) { in.StartLine = new(1) }, func(in *CondenseInput) { in.EndLine = new(4) },
		func(in *CondenseInput) { in.EndLine = new(1) }, func(in *CondenseInput) { in.Match = "x" },
		func(in *CondenseInput) { in.Cache = true }, func(in *CondenseInput) { in.Path = "../text" },
		func(in *CondenseInput) { in.MaxChars = 4 },
	} {
		in := read
		change(&in)
		if _, _, err := c.condense(t.Context(), in); err == nil {
			t.Errorf("accepted %+v", in)
		}
	}
}

func TestBatchRevisionRead(t *testing.T) {
	c := Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 2000, Lines: 80}, Store: cache.Store{Dir: t.TempDir() + "/cache", TTL: time.Hour}}
	body := strings.Repeat("original\n", 60)
	if err := os.WriteFile(c.Root+"/a", []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	since := ""
	in := CondenseInput{Op: "batch", Files: []CondenseFile{{Path: "a", Since: &since}}}
	fetch := func() inspect.Snapshot {
		t.Helper()
		r, _, err := c.condense(t.Context(), in)
		if err != nil || r.IsError {
			t.Fatal(err, r)
		}
		var s inspect.Snapshot
		if err := json.Unmarshal([]byte(r.Content[0].(*mcp.TextContent).Text), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first := fetch()
	if first.Full == nil || *first.Full != body || first.Revision == "" {
		t.Fatal(first)
	}
	since = first.Revision
	if err := os.Rename(c.Root+"/a", c.Root+"/b"); err != nil {
		t.Fatal(err)
	}
	in.Files[0].Path = "b"
	if !fetch().Unchanged {
		t.Fatal("rename lost identical revision")
	}
	if err := os.WriteFile(c.Root+"/b", []byte(body+"edited\n"), 0600); err != nil {
		t.Fatal(err)
	}
	next := fetch()
	if next.Unchanged || next.Base != since || len(next.Edits) != 1 || next.Edits[0].Insert != "edited\n" {
		t.Fatalf("%+v", next)
	}
	in.Files = append(in.Files, CondenseFile{Path: "b", StartLine: new(1), EndLine: new(1)})
	e := new(analytics.Event)
	r, _, err := c.condense(analytics.WithEvent(t.Context(), e), in)
	if err != nil || r.IsError || e.Original != int64(2*len(body+"edited\n")) || e.SavedCalls != 1 {
		t.Fatal(r, err, e)
	}
	for _, batchOnly := range []bool{true, false} {
		c.BatchOnly, c.NoCache = batchOnly, !batchOnly
		if r, _, err := c.condense(t.Context(), in); err == nil && !r.IsError {
			t.Fatal("revision accepted without snapshot support")
		}
	}
}

func TestProjectNavigation(t *testing.T) {
	c := Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 400, Lines: 10}}
	for name, body := range map[string]string{"a.go": "package app\nfunc Fee() int { return 7 }", "a.json": `{"data":[{"fee":7}]}`} {
		if err := os.WriteFile(c.Root+"/"+name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, in := range []CondenseInput{{Op: "related", Name: "Fee", Language: "go"}, {Op: "refs", Name: "Fee", Language: "go"}, {Op: "json", Path: "a.json", Pointer: "/data/0/fee"}} {
		e := new(analytics.Event)
		r, _, err := c.condense(analytics.WithEvent(t.Context(), e), in)
		if err != nil || r.IsError {
			t.Fatal(err, r)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if in.Op == "json" && (text != "7" || !e.Comparable || e.Original == 0) {
			t.Fatal(text, e)
		}
		if (in.Op == "refs" || in.Op == "related") && (!strings.Contains(text, "Fee") || e.Comparable) {
			t.Fatal(text, e)
		}
		for _, batch := range []bool{true, false} {
			restricted := c
			restricted.InspectTools, restricted.BatchOnly = batch, batch
			if _, _, err := restricted.condense(t.Context(), in); err == nil {
				t.Fatal("disabled op accepted", in)
			}
		}
	}
}

func TestCachedMatchContext(t *testing.T) {
	c := Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 500, Lines: 20}, Store: cache.Store{Dir: t.TempDir() + "/cache", TTL: time.Hour}}
	if err := os.WriteFile(c.Root+"/file", []byte("before\nhit\nafter\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		radius *int
		want   string
	}{{nil, "2: hit"}, {new(1), "1- before\n2: hit\n3- after"}, {new(0), "2: hit"}, {new(1), "1- before\n2: hit\n3- after"}} {
		for _, in := range []CondenseInput{{Op: "read", Cache: true, Match: "hit", Path: "file", Context: q.radius}, {Op: "batch", Files: []CondenseFile{{Path: "file", Match: "hit", Context: q.radius}}}} {
			r, _, err := c.condense(t.Context(), in)
			if err != nil || r.IsError || r.Content[0].(*mcp.TextContent).Text != q.want {
				t.Fatal(q, r, err)
			}
		}
	}
	for _, in := range []CondenseInput{{Op: "read", Path: "file", Context: new(1)}, {Op: "read", Path: "file", Match: "hit", Context: new(21)}} {
		if _, _, err := c.condense(t.Context(), in); err == nil {
			t.Fatal(in)
		}
	}
}
