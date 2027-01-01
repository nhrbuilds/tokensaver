package run

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeShim writes a shell script named name that prints body and exits with
// exit, so the run path is exercised without the real tool installed.
func writeShim(t *testing.T, dir, name, body string, exit int) {
	t.Helper()
	script := "#!/bin/sh\ncat <<'BODY'\n" + body + "BODY\n"
	if exit != 0 {
		script += "exit " + itoaTest(exit) + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
}

// mocha's spec reporter drops only the passing test lines and keeps the whole
// failure.
func TestRunMochaAnalyzer(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	var b strings.Builder
	b.WriteString("\n\n  suite\n")
	for i := 0; i < 150; i++ {
		b.WriteString("    \u2714 case " + itoaTest(i) + "\n")
	}
	b.WriteString("    1) buried failure\n\n")
	b.WriteString("  150 passing (12ms)\n  1 failing\n\n")
	b.WriteString("  1) suite\n       buried failure:\n\n")
	b.WriteString("      AssertionError: receipt total: got 6119 want 4229\n")
	b.WriteString("      at Context.<anonymous> (test.js:203:44)\n")
	writeShim(t, dir, "mocha", b.String(), 1)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"mocha", "test.js"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "mocha" {
		t.Fatalf("mocha should use the mocha analyzer, got %q", s.Filter)
	}
	if s.Exit != 1 {
		t.Fatalf("exit %d", s.Exit)
	}
	body := out.String()
	for _, needle := range []string{"buried failure", "got 6119 want 4229", "test.js:203:44", "150 passing"} {
		if !strings.Contains(body, needle) {
			t.Fatalf("mocha summary dropped %q:\n%s", needle, body)
		}
	}
	if strings.Contains(body, "case 0") {
		t.Fatalf("passing test lines should be dropped:\n%s", body)
	}
	if s.Returned >= s.Original {
		t.Fatalf("no reduction: %+v", s)
	}
}

// markdownlint's text is parsed and every finding kept.
func TestRunMarkdownlintAnalyzer(t *testing.T) {
	needShell(t)
	dir := t.TempDir()
	// One file with 40 long lines: the same MD013 finding repeats, so it folds
	// with a range. A second rule keeps its own line.
	var b strings.Builder
	for i := 1; i <= 40; i++ {
		b.WriteString("doc.md:" + itoaTest(i) + ":81 error MD013/line-length Line length [Expected: 80; Actual: 106]\n")
	}
	b.WriteString("doc.md:50:1 error MD018/no-missing-space-atx No space after hash\n")
	writeShim(t, dir, "markdownlint", b.String(), 1)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"markdownlint", "docs"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "markdownlint" {
		t.Fatalf("markdownlint should use its analyzer, got %q", s.Filter)
	}
	body := out.String()
	// Both rules appear, and the 40 repeats of MD013 fold with a range.
	if !strings.Contains(body, "error MD013") || !strings.Contains(body, "error MD018") {
		t.Fatalf("a rule was dropped:\n%s", body)
	}
	if !strings.Contains(body, "(×40)") || !strings.Contains(body, "doc.md:1-40") {
		t.Fatalf("the 40 repeats should fold with a range:\n%s", body)
	}
}
