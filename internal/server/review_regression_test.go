package server

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestPreserveShellInvocation(t *testing.T) {
	c := shimConfig(t, "pytest", "echo \"$MODE\"; echo '=== 1 passed in 0.1s ==='\n")
	event := new(analytics.Event)
	result, _, err := c.command(analytics.WithEvent(context.Background(), event), "condensed_shell", ShellInput{Command: "env", Args: []string{"MODE=expected", "pytest"}})
	if err != nil || result.IsError || event.Original != int64(len("expected\n=== 1 passed in 0.1s ===\n")) {
		t.Fatalf("result=%v err=%v event=%+v", result, err, event)
	}
	assertRanOnce(t, c)
}
func TestPreserveBatchOrder(t *testing.T) {
	dir := t.TempDir()
	c := Config{Root: dir, Limits: condense.Limits{Chars: 100, Lines: 10}}
	for k, v := range map[string]string{"a": strings.Repeat("a", 75), "b": "b"} {
		if err := os.WriteFile(dir+"/"+k, []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, names := range [][]string{{"a", "b"}, {"b", "a"}} {
		result, _, err := c.Batch(context.Background(), BatchInput{Files: []ReadInput{{Path: names[0]}, {Path: names[1]}}})
		if err != nil || result.IsError {
			t.Errorf("order %v: %v %v", names, result, err)
		}
	}
}
func TestPreserveSourceLines(t *testing.T) {
	w := condense.Alloc("needle ", condense.Limits{Chars: 100, Lines: 20, Strip: true})
	w.Write([]byte("a\n\n\nneedle \n"))
	if got := w.Finish(); got != "4: needle " {
		t.Fatal(got)
	}
}

func TestAnalysisCountsBytesOnce(t *testing.T) {
	c := shimConfig(t, "pytest", "echo '=== 1 passed in 0.1s ==='\n")
	event := new(analytics.Event)
	_, _, err := c.command(analytics.WithEvent(context.Background(), event), "condensed_shell", ShellInput{Command: "pytest"})
	if err != nil || event.Original != int64(len("=== 1 passed in 0.1s ===\n")) {
		t.Fatalf("%v %+v", err, event)
	}
}

func TestBatchExactBoundaries(t *testing.T) {
	c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 12, Lines: 3}}
	for name, text := range map[string]string{"a": "界界界\n", "b": ""} {
		if err := os.WriteFile(c.Root+"/"+name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, names := range [][]string{{"a", "b"}, {"b", "a"}} {
		r, _, err := c.Batch(t.Context(), BatchInput{Files: []ReadInput{{Path: names[0]}, {Path: names[1]}}})
		if err != nil || r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "界界界\n") {
			t.Fatalf("%v: %v %v", names, r, err)
		}
	}
}

func TestCachedReadSameMetadata(t *testing.T) {
	c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 100, Lines: 10}, Store: cache.Store{Dir: t.TempDir() + "/cache", TTL: time.Hour}}
	stamp := time.Now().Add(-time.Hour)
	path := c.Root + "/file"
	for i, want := range []string{"first", "other", "other"} {
		if err := os.WriteFile(path, []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
		e := new(analytics.Event)
		r, _, err := c.read(analytics.WithEvent(t.Context(), e), "cached_read", true, ReadInput{Path: "file"})
		if err != nil || r.IsError {
			t.Fatal(err, r)
		}
		if got := r.Content[0].(*mcp.TextContent).Text; got != want || (e.Cache == "hit") != (i == 2) {
			t.Errorf("want %q got %q (%s)", want, got, e.Cache)
		}
	}
}

func TestLiteralReadNeverSamples(t *testing.T) {
	c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 200, Lines: 2}, Compact: true}
	if err := os.WriteFile(c.Root+"/log", []byte("hit 1\nhit 2\nhit 3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	result, _, err := c.read(t.Context(), "read", false, ReadInput{Path: "log", Match: "hit"})
	if err != nil || !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "budget") {
		t.Fatalf("expected a budget error, got %+v, %v", result, err)
	}
}
