package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"tokensaver/internal/cache"
)

func TestDeltaFreshSelections(t *testing.T) {
	c := autoFixture(t)
	c.Store = cache.Store{Dir: filepath.Join(t.TempDir(), "hashes"), TTL: time.Minute}
	for _, a := range []CondenseInput{
		{Op: "read", Path: "source.go"},
		{Op: "read", Path: "source.go", Match: "placeOrder"},
		{Op: "brief", Task: "Explain placeOrder in source.go"},
		{Op: "json", Path: "config.json", Pointer: "/dev"},
		{Op: "refs", Name: "placeOrder"},
		{Op: "symbols", Name: "placeOrder", Source: true},
		{Op: "related", Name: "placeOrder"},
	} {
		expected := viewText(t, c, a)
		a.Since = "delta"
		tag, body, ok := strings.Cut(viewText(t, c, a), " full\n")
		if !ok || body != expected {
			t.Fatal(a, body)
		}
		a.Since = tag
		if got := viewText(t, c, a); got != "delta unchanged\n" {
			t.Fatal(a, got)
		}
	}
	first, last := 1, 20
	a := CondenseInput{Op: "read", Path: "notes.md", StartLine: &first, EndLine: &last, Since: "delta"}
	tag, _, _ := strings.Cut(viewText(t, c, a), " full\n")
	a.Since = tag
	first, last = 2, 21
	if got := viewText(t, c, a); !strings.HasSuffix(got, `[[1,1,""],[21,0,"21: word\n"]]`) {
		t.Fatal(got)
	}
	first, last = 1, 20
	other := autoFixture(t)
	other.Store = c.Store
	if got := viewText(t, other, a); !strings.Contains(got, " full\n") {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(c.Root, a.Path)); err != nil {
		t.Fatal(err)
	}
	if got, _, err := c.condense(t.Context(), a); err == nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestDeltaDisabledOrSensitive(t *testing.T) {
	c := autoFixture(t)
	c.Store = cache.Store{Dir: filepath.Join(t.TempDir(), "hashes"), TTL: time.Minute}
	a := CondenseInput{Op: "read", Path: "private.txt", Since: "delta"}
	if _, _, err := c.condense(t.Context(), a); !errors.Is(err, errSensitive) {
		t.Fatal(err)
	}
	a.Path = "notes.md"
	c.NoCache = true
	if _, _, err := c.condense(t.Context(), a); err == nil {
		t.Fatal("no-cache accepted")
	}
	c.NoCache = false
	for _, bad := range []CondenseInput{
		{Op: "batch", Files: []CondenseFile{{Path: a.Path, Since: &a.Since}, {Path: a.Path}}},
		{Op: "read", Path: a.Path, Since: "delta", Cache: true},
		{Op: "shell", Since: "delta"},
		{Op: "read", Path: a.Path, Since: "delta:invalid"},
	} {
		if _, _, err := c.condense(t.Context(), bad); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := os.Stat(c.Store.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestBatchDeltaChecksEveryFile(t *testing.T) {
	c := autoFixture(t)
	c.Store = cache.Store{Dir: filepath.Join(t.TempDir(), "hashes"), TTL: time.Minute}
	a := CondenseInput{Op: "batch", Files: []CondenseFile{{Path: "notes.md"}, {Path: "source.go"}}}
	want := viewText(t, c, a)
	a.Since = "delta"
	tag, body, ok := strings.Cut(viewText(t, c, a), " full\n")
	if !ok || body != want {
		t.Fatal(body)
	}
	a.Since = tag
	if got := viewText(t, c, a); got != "delta unchanged\n" {
		t.Fatal(got)
	}
	a.Files[0].Since = &tag
	if _, _, err := c.condense(t.Context(), a); err == nil {
		t.Fatal("nested delta")
	}
	a.Files[0].Since = nil
	putBriefFile(t, c, "source.go", "package test\nfunc placeOrder(){sendEmail()}\n")
	if got := viewText(t, c, a); !strings.HasSuffix(got, `[[35,1,"package test\n"]]`) {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(c.Root, "notes.md")); err != nil {
		t.Fatal(err)
	}
	if result, _, err := c.condense(t.Context(), a); err == nil && !result.IsError {
		t.Fatal(result)
	}
}
