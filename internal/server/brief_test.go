package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

func TestBriefBoundsAndAccounting(t *testing.T) {
	root := t.TempDir()
	c := Config{Root: root, Limits: condense.Limits{Chars: 1024, Lines: 50, Strip: true}, Adaptive: true}
	for _, name := range []string{"file", "second"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("  abc  \n\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e := new(analytics.Event)
	in := BriefInput{Paths: []string{"file", "second"}}
	got, err := c.Brief(analytics.WithEvent(t.Context(), e), in)
	if err != nil || !strings.Contains(got, ">   abc  \n> \n") || e.Original != 18 || e.SavedCalls != 1 || !e.Comparable {
		t.Fatalf("%q %v %+v", got, err, e)
	}
	c.Limits.Chars = len(got)
	if _, err := c.Brief(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	c.Limits.Chars--
	if out, err := c.Brief(t.Context(), in); err == nil || out != "" {
		t.Fatalf("partial output %q (%v)", out, err)
	}
}

func TestBriefConfined(t *testing.T) {
	c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 8000, Lines: 200}}
	outside := filepath.Join(t.TempDir(), "other")
	if err := os.WriteFile(outside, []byte("out of project"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, in := range []BriefInput{{TestLog: outside}, {Paths: []string{outside}}, {Include: []string{outside}}} {
		if out, err := c.Brief(t.Context(), in); err == nil || out != "" {
			t.Fatalf("read outside root: %q %v", out, err)
		}
	}
}
