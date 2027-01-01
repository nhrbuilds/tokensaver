package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/recall"
)

// The MCP shell op must drive the search analyzers too: a recursive grep is
// regrouped by file and every match survives, not just the first N a line cap
// would keep.
func TestShellOpUsesGrepAnalyzer(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	// A grep shim that prints a recursive result with two files and several
	// matches each, in the exact "path:line:content" shape.
	report := "src/a/file.go:1:x NEEDLE\n" +
		"src/a/file.go:7:y NEEDLE\n" +
		"src/a/file.go:9:z NEEDLE\n" +
		"src/b/other.go:3:p NEEDLE\n" +
		"src/b/other.go:4:q NEEDLE\n"
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("cat <<'GREP'\n")
	// Repeated so the grouping saves more than the recall hint costs; a view
	// that cannot carry the hint is not returned.
	b.WriteString(strings.Repeat(report, 4))
	b.WriteString("GREP\n")
	os.WriteFile(filepath.Join(dir, "grep"), []byte(b.String()), 0755)
	// Grouping needs the printed names to exist where the command runs.
	for _, f := range []string{"src/a/file.go", "src/b/other.go"} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), nil, 0o644)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "grep", "args": []string{"-rn", "NEEDLE", "."}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	// Every match line survives (20) and each file header appears once per run
	// of its matches.
	if n := strings.Count(got, "NEEDLE"); n != 20 {
		t.Fatalf("want all 20 matches kept, got %d:\n%s", n, got)
	}
	if strings.Count(got, "src/a/file.go") != 4 || !strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("the path header should appear once:\n%s", got)
	}
}

// A grep detail flag (counts) is an explicit request and must pass through
// untouched.
func TestShellOpGrepDetailUntouched(t *testing.T) {
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	var b strings.Builder
	b.WriteString("#!/bin/sh\n")
	b.WriteString("printf 'src/a/file.go:3\\nsrc/b/other.go:2\\n'\n")
	os.WriteFile(filepath.Join(dir, "grep"), []byte(b.String()), 0755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Store:   cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "grep", "args": []string{"-rc", "NEEDLE", "."}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	if !strings.Contains(got, "src/a/file.go:3") || strings.Contains(got, "  ") {
		t.Fatalf("a count result must pass through unchanged:\n%s", got)
	}
}
