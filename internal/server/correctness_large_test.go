package server

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestCorrectnessLargeSingleLineRefusedWithNarrowPointer(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat("a", 30000) + "NEEDLE" + strings.Repeat("b", 30000)
	writeFiles(t, root, map[string]string{"long.txt": line + "\n"})
	limits := condense.Limits{Chars: 1000, Lines: 20}
	c := Config{Root: root, InspectTools: true, Limits: limits}
	cl := correctnessSession(t, c)
	cases := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"full read", map[string]any{"op": "read", "path": "long.txt"}, []string{"exceeds the budget", "columns"}},
		{"match read", map[string]any{"op": "read", "path": "long.txt", "match": "NEEDLE"}, []string{"matching line exceeds the budget", "columns"}},
		{"range read", map[string]any{"op": "read", "path": "long.txt", "start_line": 1, "end_line": 1}, []string{"exceeds", "columns"}},
		{"select whole line", map[string]any{"op": "select", "path": "long.txt", "match": "NEEDLE"}, []string{"exceeds", "no single call"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, failed, err := correctnessCall(t.Context(), cl, tc.args)
			if err != nil {
				t.Fatalf("protocol error: %v", err)
			}
			if !failed {
				t.Fatalf("a 60 KB line was accepted: %.120q", text)
			}
			low := strings.ToLower(text)
			for _, want := range tc.want {
				if !strings.Contains(low, strings.ToLower(want)) {
					t.Errorf("refusal %q does not mention %q", text, want)
				}
			}
			if len(text) > 4096 {
				t.Errorf("refusal is unbounded: %d bytes", len(text))
			}
		})
	}
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{
		"op": "select", "name": "columns", "path": "long.txt", "match": "NEEDLE", "context": 32,
	})
	if err != nil || failed {
		t.Fatalf("column excerpt failed: %q %v %v", text, failed, err)
	}
	if !fits(text, limits) {
		t.Errorf("column excerpt exceeds budget: %d runes, %d lines", utf8.RuneCountInString(text), strings.Count(text, "\n")+1)
	}
	if !strings.Contains(text, "NEEDLE") || !strings.Contains(text, "L1 B") {
		t.Errorf("column excerpt lost the match: %q", text)
	}
}

func TestCorrectnessVeryLargeFileRefused(t *testing.T) {
	root := t.TempDir()
	chunk := strings.Repeat("0123456789abcdef\n", 4096)
	body := strings.Repeat(chunk, 140) // over 8 MiB, the lossless ceiling
	writeFiles(t, root, map[string]string{"huge.txt": body})
	limits := condense.Limits{Chars: 1000, Lines: 20}
	c := Config{Root: root, InspectTools: true, Limits: limits}
	cl := correctnessSession(t, c)
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "huge.txt"})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	if !failed {
		t.Fatalf("a %.1f MiB file was accepted", float64(len(body))/(1<<20))
	}
	if !strings.Contains(text, "lossless limit") && !strings.Contains(strings.ToLower(text), "narrow") {
		t.Errorf("refusal does not disclose the limit: %q", text)
	}
	if len(text) > 4096 {
		t.Errorf("large file refusal is unbounded: %d bytes", len(text))
	}
	text, failed, err = correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "huge.txt", "match": "0123"})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	if !failed {
		t.Fatalf("select accepted a %.1f MiB file", float64(len(body))/(1<<20))
	}
	if !strings.Contains(text, "2 MiB") {
		t.Errorf("select refusal does not name the limit: %q", text)
	}
}

func TestCorrectnessLargeSelectRefusedWithPaginationHint(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	for i := range 500 {
		b.WriteString("hit record ")
		b.WriteString(strings.Repeat("x", 10))
		b.WriteString("\n")
		_ = i
	}
	writeFiles(t, root, map[string]string{"hits.txt": b.String()})
	limits := condense.Limits{Chars: 600, Lines: 40}
	c := Config{Root: root, InspectTools: true, Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute}, Limits: limits}
	cl := correctnessSession(t, c)
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "hits.txt", "match": "hit record"})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	if !failed {
		t.Fatalf("large select succeeded: %.120q", text)
	}
	if !strings.Contains(text, `"since":"page"`) {
		t.Errorf("large select refusal does not point at pagination: %q", text)
	}
	if strings.Contains(text, "L1-") {
		t.Errorf("large select refusal carries a partial selection: %q", text)
	}
}
