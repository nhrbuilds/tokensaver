package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/inspect"
)

func viewText(t *testing.T, c Config, a CondenseInput) string {
	t.Helper()
	result, _, err := c.condense(t.Context(), a)
	if err != nil || result.IsError {
		t.Fatal(a, err, result)
	}
	return result.Content[0].(*mcp.TextContent).Text
}

func TestViewReadAndBatch(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	first, last := 1, 1
	a := CondenseInput{Op: "read", Path: "source.go", StartLine: &first, EndLine: &last, Since: "view"}
	out := viewText(t, c, a)
	tag, body, ok := strings.Cut(out, "\n")
	if !ok || !validView(tag) || body != "1: package main\n" {
		t.Fatal(out)
	}
	a.Since = tag
	const same = "view unchanged\n"
	if got := viewText(t, c, a); got != same {
		t.Fatal(got)
	}
	// Editing outside a selected range does not change its rendered bytes.
	putBriefFile(t, c, "source.go", "package main\nfunc somethingElse(){}\n")
	b := CondenseInput{Op: "batch", Files: []CondenseFile{{Path: a.Path, StartLine: &first, EndLine: &last, Since: &tag}, {Path: "config.json"}}}
	if got := viewText(t, c, b); !strings.Contains(got, same) || !strings.Contains(got, "1234567890") {
		t.Fatal(got)
	}
	putBriefFile(t, c, "source.go", "package test\nfunc somethingElse(){}\n")
	if got := viewText(t, c, a); !strings.HasSuffix(got, "\n1: package test\n") || strings.HasPrefix(got, tag) {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(c.Root, a.Path)); err != nil {
		t.Fatal(err)
	}
	if result, _, err := c.condense(t.Context(), a); err == nil || result != nil {
		t.Fatal(result, err)
	}
}

func TestViewsCompareFreshOutputs(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	for _, a := range []CondenseInput{
		{Op: "read", Path: "source.go"},
		{Op: "read", Path: "source.go", Match: "placeOrder"},
		{Op: "brief", Task: "Explain placeOrder in source.go"},
		{Op: "json", Path: "config.json", Pointer: "/dev"},
		{Op: "refs", Name: "placeOrder"},
		{Op: "symbols", Name: "placeOrder", Source: true},
		{Op: "related", Name: "placeOrder"},
	} {
		want := viewText(t, c, a)
		a.Since = "view"
		got := viewText(t, c, a)
		tag, body, ok := strings.Cut(got, "\n")
		if !ok || !validView(tag) || body != want {
			t.Fatalf("%s %q %q", a.Op, got, want)
		}
		a.Since = tag
		if got := viewText(t, c, a); got != "view unchanged\n" {
			t.Fatal(a, got)
		}
		if a.Op == "brief" {
			putBriefFile(t, c, "source.go", "// password=unit-test-credential\n")
			if result, _, err := c.condense(t.Context(), a); !errors.Is(err, errSensitive) || result != nil {
				t.Fatal(result, err)
			}
			putBriefFile(t, c, "source.go", "package main\nfunc placeOrder(){sendEmail()}\n")
		}
	}
}

func TestViewScopeErrorsAndBudgets(t *testing.T) {
	c := autoFixture(t)
	a := CondenseInput{Op: "read", Path: "notes.md", Since: "view"}
	tag, _, _ := strings.Cut(viewText(t, c, a), "\n")
	a.Since = tag
	other := autoFixture(t)
	if got := viewText(t, other, a); !strings.HasPrefix(got, viewPrefix) {
		t.Fatal("cross-project", got)
	}
	putBriefFile(t, c, "other.md", strings.Repeat("word\n", 32))
	a.Path = "other.md"
	if got := viewText(t, c, a); !strings.HasPrefix(got, viewPrefix) {
		t.Fatal("cross-file", got)
	}
	a.MaxChars = 170
	if _, _, err := c.condense(t.Context(), a); !errors.Is(err, inspect.ErrBudget) {
		t.Fatal(err)
	}
	a.MaxChars = 1
	if got, _, err := c.condense(t.Context(), a); err == nil && !got.IsError {
		t.Fatal("failed output reused")
	}
	for _, in := range []CondenseInput{
		{Op: "read", Path: "notes.md", Since: "invalid"},
		{Op: "read", Path: "notes.md", Since: tag + "="},
		{Op: "read", Path: "notes.md", Since: "view", Cache: true},
		{Op: "read", Path: "notes.md", Since: "view", StripNoise: new(true)},
		{Op: "shell", Since: "view", Command: "invalid"},
		{Op: "log", Path: "run.log", Since: "view"},
	} {
		if _, _, err := c.condense(t.Context(), in); err == nil {
			t.Fatal(in)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := c.condense(ctx, a); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
