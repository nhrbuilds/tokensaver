package server

import (
	"errors"
	"strings"
	"testing"
	"tokensaver/internal/analytics"
)

func TestSectionDraft(t *testing.T) {
	c := autoFixture(t)
	const source = "# Start\ncontext excluded\n\n## Get started\nUse setup.\n### Linux\nTry apt.\n\n## Backup\nSave data.\n## Finish\nall done"
	putBriefFile(t, c, "guide.md", source)
	putBriefFile(t, c, "extra.MARKDOWN", "# FAQ\nTry again.")
	q := "Compare guide.md#get-started and guide.md#linux with extra.MARKDOWN#faq."
	e := new(analytics.Event)
	got, err := c.AgentBriefs(analytics.WithEvent(t.Context(), e), []string{q}, "codex")
	if err != nil || !strings.Contains(got, "lines 4-8") || strings.Count(got, "Try apt.") != 1 || !strings.Contains(got, "Try again.") || strings.Contains(got, "excluded") || strings.Contains(got, "Save data.") || !strings.HasSuffix(got, "\nTask\n"+q+"\n") {
		t.Fatal(err, got)
	}
	if !e.Comparable || e.SavedCalls != 1 || e.Original != int64(len(source)+len("# FAQ\nTry again.")) {
		t.Fatal(e)
	}
	got, err = c.AutoBrief(t.Context(), "1. Check guide.md#backup\n2. Check guide.md#backup and guide.md#finish", false)
	if err != nil || strings.Count(got, "Save data.") != 1 || !strings.Contains(got, "For 1, 2") || !strings.Contains(got, "all done") || strings.Contains(got, "Check guide") {
		t.Fatal(err, got)
	}
	for _, q := range []string{"Inspect guide.md and guide.md#backup", "Check guide.md#backup and guide.md", "Read the entire guide.md#backup"} {
		got, err := c.AutoBrief(t.Context(), q, false)
		if err != nil || !strings.Contains(got, "context excluded") || !strings.Contains(got, "all done") {
			t.Fatal(q, err, got)
		}
	}
}

func TestSectionFailsClosed(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "manual.md", "# Title\nbody\n# Usage\nfirst\n# Usage\nsecond\n")
	for _, q := range []string{"Read manual.md#usage", "Read missing.md#install", "Read manual.md#foo and source.go", "Read ../manual.md#title", "Read manual.md#title and manual.md:2", "Read manual.md:2 and manual.md#title", "Read manual.md# and config.json", "Read manual.md#title/../foo", "Read manual.md#title and manual.md#absent"} {
		if got, err := c.AutoBrief(t.Context(), q, false); err == nil || got != "" {
			t.Errorf("expected failure for %q: %q %v", q, got, err)
		}
	}
	putBriefFile(t, c, "data.md", "# Public\nbody\n# Hidden\npassword=unit-test-value\n")
	if got, err := c.AutoBrief(t.Context(), "Read data.md#public", false); !errors.Is(err, errSensitive) || got != "" {
		t.Fatal(got, err)
	}
	c.Limits.Lines = 3
	if got, err := c.AutoBrief(t.Context(), "Read manual.md#title", true); err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestParentQualifiedSections(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "guide.md", "# Deploy\n## Linux\n### Setup\nUse a package.\n## Mac\n### Setup\nUse an image.\n")
	for _, path := range []string{"linux/setup", "deploy/linux/setup"} {
		got, err := c.AutoBrief(t.Context(), "Read guide.md#"+path, false)
		if err != nil || !strings.Contains(got, "Use a package.") || strings.Contains(got, "Use an image.") {
			t.Fatal(path, err, got)
		}
	}
	for _, path := range []string{"setup", "deploy/setup", "linux//setup", "/linux/setup", "linux/../setup", "linux/setup/", "1/2/3/4/5/6/7"} {
		if got, err := c.AutoBrief(t.Context(), "Read guide.md#"+path, false); err == nil || got != "" {
			t.Fatal(path, err, got)
		}
	}
}
