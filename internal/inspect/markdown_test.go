package inspect

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestMarkdownSections(t *testing.T) {
	const prefix = "preface\r\n\r\n"
	const parent = "  ## Café, API_v2! ###\r\nbody\r\n\r\n### Child\r\nmore\r\n"
	const skip = "## Skip\r\nno\r\n"
	const last = "# Tail"
	data := []byte(prefix + parent + skip + last)
	got, err := MarkdownSections(t.Context(), data, []string{"tail", "child", "CAFÉ-api_v2", "child"})
	want := []SourceRange{
		{len(prefix), len(prefix + parent), 3, 7},
		{len(prefix + parent + skip), len(data), 10, 10},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func TestMarkdownSectionsMixedHeadings(t *testing.T) {
	const prefix = "# Intro\n\n"
	const parent = "First part\n----------\n\n### Deeper\ntext\n\n"
	const next = "Second part\n-----------\nbody\n\n"
	const last = "New chapter\n===========\nlast line"
	data := []byte(prefix + parent + next + last)
	got, err := MarkdownSections(t.Context(), data, []string{"new-chapter", "first-part"})
	want := []SourceRange{
		{len(prefix), len(prefix + parent), 3, 8},
		{len(prefix + parent + next), len(data), 13, 15},
	}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func TestMarkdownSectionsIgnoreExamples(t *testing.T) {
	const body = "# Usage\n\n```md\n# Usage\n```\n\n~~~\n## Hidden\n~~~\n\n> # Usage\n\n    # Usage\n\n"
	got, err := MarkdownSections(t.Context(), []byte(body+"# Done\n"), []string{"usage"})
	want := []SourceRange{{0, len(body), 1, 14}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func TestMarkdownSectionsFailClosed(t *testing.T) {
	const doc = "# Valid\n\n## Same!\n\nOther\n\nSame\n----\n\n~~~\n# Hidden\n~~~\n"
	for _, anchors := range [][]string{nil, {""}, {"valid", "same"}, {"valid", "missing"}, {"hidden"}} {
		if got, err := MarkdownSections(t.Context(), []byte(doc), anchors); got != nil || err == nil {
			t.Errorf("anchors %q returned %v, %v", anchors, got, err)
		}
	}
	for _, input := range []string{"# Valid\n\x00", "# Valid\n\xff"} {
		if got, err := MarkdownSections(t.Context(), []byte(input), []string{"valid"}); got != nil || err == nil {
			t.Errorf("input %q returned %v, %v", input, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := MarkdownSections(ctx, []byte(doc), []string{"valid"}); got != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled selection returned %v, %v", got, err)
	}
}

func TestMarkdownSectionsAdjacent(t *testing.T) {
	const first = "# Top\n\n"
	const second = "# Final\n"
	got, err := MarkdownSections(t.Context(), []byte(first+second), []string{"final", "top"})
	want := []SourceRange{{0, len(first), 1, 2}, {len(first), len(first + second), 3, 3}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v, want %v", got, err, want)
	}
}

func TestMarkdownSectionsQualifiedAnchors(t *testing.T) {
	const before = "# Install\n\nLinux\n-----\n\n"
	const start = "#### Start!\nbody\n\n"
	const middle = "## Windows\n### Start\n\n# Repair\n\n## Linux\n"
	const end = "### Start"
	data := []byte(before + start + middle + end)
	for _, anchors := range [][]string{
		{"install/Linux/start", "repair/linux/start"},
		{"repair/linux/start", "install/linux/start", "INSTALL/LINUX/START"},
	} {
		got, err := MarkdownSections(t.Context(), data, anchors)
		want := []SourceRange{
			{len(before), len(before + start), 6, 8},
			{len(before + start + middle), len(data), 15, 15},
		}
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("anchors %q returned %v, %v, want %v", anchors, got, err, want)
		}
	}
	got, err := MarkdownSections(t.Context(), data, []string{"windows/start", "install/windows", "install/windows/start"})
	want := []SourceRange{{len(before + start), len(before + start + "## Windows\n### Start\n\n"), 9, 11}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("overlapping paths returned %v, %v, want %v", got, err, want)
	}
	for _, key := range []string{"start", "linux/start", "install/start", "repair/windows/start", "/start", "install/", "install//linux", "a/b/c/d/e/f/g"} {
		if got, err := MarkdownSections(t.Context(), data, []string{"install", key}); err == nil || got != nil {
			t.Errorf("invalid or ambiguous path %q returned %v, %v", key, got, err)
		}
	}
}

func TestMarkdownSectionsUnrelatedParent(t *testing.T) {
	for _, parent := range []string{"", "!!!", strings.Repeat("Long Title ", 2048)} {
		data := []byte("# One\n## " + parent + "\n###### Child\n")
		if got, err := MarkdownSections(t.Context(), data, []string{"one/child"}); err == nil || got != nil {
			t.Fatalf("skipped a parent of length %d: %v, %v", len(parent), got, err)
		}
	}
}
