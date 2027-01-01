package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// ── git status ────────────────────────────────────────────────────────────

const gitStatusOut = `On branch main
Your branch is up to date with 'origin/main'.

Changes not staged for commit:
  (use "git add <file>..." to update what will be committed)
  (use "git restore <file>..." to discard changes in working directory)
	modified:   internal/run/run.go
	modified:   internal/server/config.go

Untracked files:
  (use "git add <file>..." to include in what will be committed)
	internal/analyze/

no changes added to commit (use "git add" and/or "git commit -a")
`

func TestReduceGitStatusKeepsEveryState(t *testing.T) {
	res := ReduceForTest("git-status", []byte(gitStatusOut))
	for _, needle := range []string{
		"On branch main",
		"Your branch is up to date with 'origin/main'.",
		"Changes not staged for commit:",
		"modified:   internal/run/run.go",
		"modified:   internal/server/config.go",
		"Untracked files:",
		"internal/analyze/",
		"no changes added to commit",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("git status summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The standalone advice lines are the only thing dropped. The summary
	// line "no changes added to commit (use …)" is a state line and stays.
	for _, line := range strings.Split(res.Text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "(use \"git") {
			t.Fatalf("advice line kept: %q", line)
		}
	}
}

func TestReduceGitStatusRejectsShortForm(t *testing.T) {
	// Porcelain and short output is a detail the user asked for; it must be
	// left to the generic path.
	for _, in := range []string{
		"",
		" M internal/run/run.go\n?? new.go\n",
		"hello world\n",
	} {
		if r := ReduceForTest("git-status", []byte(in)); r.Text != "" {
			t.Fatalf("non-human status claimed: %q", r.Text)
		}
	}
}

func TestPlanGitStatus(t *testing.T) {
	if p, ok := Analyze([]string{"git", "status"}); !ok || p.Name != "git-status" {
		t.Fatalf("git status plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"git", "-C", "repo", "status"}); !ok || p.Name != "git-status" {
		t.Fatalf("git -C status plan: %v %q", ok, p.Name)
	}
	// A detail flag asks for a machine-readable form and vetoes the analyzer,
	// the same way the policy vetoes wrapping.
	for _, a := range [][]string{
		{"git", "status", "--short"},
		{"git", "status", "--porcelain"},
		{"git", "status", "-s"},
	} {
		if p, ok := Analyze(a); ok {
			t.Fatalf("%v must not be claimed (got %q)", a, p.Name)
		}
	}
}

// ── git log ───────────────────────────────────────────────────────────────

const gitLogOut = `commit a4354883c6410e3cc3d3fe5d55d50f385d41f1fb
Author: Alice <alice@example.com>
Date:   Sat Dec 19 16:05:46 2026 +0600

    Verify proxy and delegation against a live provider
    
    A long body that explains the change in several paragraphs. It holds
    the reasoning a reader wants, and recall must keep it in full.
    
    Co-Authored-By: Someone <someone@example.com>

commit 192a7b86b500b78042dcc8d8a97e347e10676d76
Author: Bob <bob@example.com>
Date:   Sat Dec 19 15:46:23 2026 +0600

    Harden session lifecycle
`

func TestReduceGitLogCollapsesBodies(t *testing.T) {
	res := ReduceForTest("git-log", []byte(gitLogOut))
	for _, needle := range []string{
		"commit a4354883c6410e3cc3d3fe5d55d50f385d41f1fb",
		"Author: Alice <alice@example.com>",
		"Verify proxy and delegation against a live provider",
		"commit 192a7b86b500b78042dcc8d8a97e347e10676d76",
		"Harden session lifecycle",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("git log summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The body is dropped and disclosed.
	if strings.Contains(res.Text, "several paragraphs") {
		t.Fatalf("body kept:\n%s", res.Text)
	}
	if !res.Cut {
		t.Fatal("dropping bodies must be disclosed as a cut")
	}
	// Both commits are present.
	if n := strings.Count(res.Text, "\ncommit ") + boolToInt(strings.HasPrefix(res.Text, "commit ")); n != 2 {
		t.Fatalf("want 2 commits, got %d:\n%s", n, res.Text)
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestPlanGitLogRefusesFormats(t *testing.T) {
	for _, argv := range [][]string{
		{"git", "log", "--oneline"},
		{"git", "log", "--stat"},
		{"git", "log", "-p"},
		{"git", "log", "--name-only"},
		{"git", "log", "-p1"},
		{"git", "log", "--format=%H%x00%s"},
		{"git", "log", "--graph"},
	} {
		if p, ok := Analyze(argv); ok {
			t.Fatalf("%v must not be claimed (got %q)", argv, p.Name)
		}
	}
	if p, ok := Analyze([]string{"git", "log", "-n", "20"}); !ok || p.Name != "git-log" {
		t.Fatalf("git log -n 20 should plan: %v %q", ok, p.Name)
	}
}

func TestReduceGitLogRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "abc123 subject\n"} {
		if r := ReduceForTest("git-log", []byte(in)); r.Text != "" {
			t.Fatalf("foreign log claimed: %q", r.Text)
		}
	}
}

// ── grep / ripgrep ────────────────────────────────────────────────────────

func TestReduceGrepGroupsAndKeepsEveryMatch(t *testing.T) {
	var b strings.Builder
	for f := 0; f < 3; f++ {
		for i := 1; i <= 10; i++ {
			fmt.Fprintf(&b, "internal/pkg%d/file.go:%d:func F%d() {}\n", f, i*4, i)
		}
	}
	raw := b.String()
	res := ReduceForTest("grep", []byte(raw))
	for f := 0; f < 3; f++ {
		if !strings.Contains(res.Text, fmt.Sprintf("internal/pkg%d/file.go", f)) {
			t.Fatalf("file header dropped for pkg%d:\n%s", f, res.Text)
		}
	}
	// Every match line is present with its number and content.
	for f := 0; f < 3; f++ {
		for i := 1; i <= 10; i++ {
			needle := fmt.Sprintf("%d:func F%d() {}", i*4, i)
			if !strings.Contains(res.Text, needle) {
				t.Fatalf("match dropped: %q", needle)
			}
		}
	}
	if len(res.Text) >= len(raw) {
		t.Fatalf("grouping did not shrink: %d -> %d", len(raw), len(res.Text))
	}
}

func TestReduceGrepKeepsRepeatedFileOnce(t *testing.T) {
	raw := "a/b.go:1:x\na/b.go:2:y\na/b.go:3:z\n"
	res := ReduceForTest("grep", []byte(raw))
	if strings.Count(res.Text, "a/b.go") != 1 {
		t.Fatalf("path header repeated:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "  1:x") || !strings.Contains(res.Text, "  3:z") {
		t.Fatalf("match lost:\n%s", res.Text)
	}
}

func TestReduceGrepRejectsSingleFileNumbers(t *testing.T) {
	// "12:content" is a single-file grep result, not a path:line listing, and
	// must not be regrouped into nonsense.
	raw := "12:func A() {}\n13:func B() {}\n14:func C() {}\n"
	if r := ReduceForTest("grep", []byte(raw)); r.Text != "" {
		t.Fatalf("single-file result was regrouped: %q", r.Text)
	}
}

func TestReduceGrepRejectsMixed(t *testing.T) {
	raw := "a/b.go:1:x\nnot a match line\n"
	if r := ReduceForTest("grep", []byte(raw)); r.Text != "" {
		t.Fatalf("mixed output was regrouped: %q", r.Text)
	}
}

func TestPlanGrepRefusesDetailFlags(t *testing.T) {
	for _, argv := range [][]string{
		{"grep", "-rc", "TODO", "."},
		{"grep", "-l", "TODO", "."},
		{"grep", "-c", "TODO", "."},
		{"grep", "--count", "TODO", "."},
		{"grep", "-A", "3", "TODO", "."},
		{"grep", "-C3", "TODO", "."},
		{"rg", "-c", "TODO", "."},
		{"rg", "--json", "TODO", "."},
	} {
		if p, ok := Analyze(argv); ok {
			t.Fatalf("%v must not be claimed (got %q)", argv, p.Name)
		}
	}
	for _, argv := range [][]string{
		{"grep", "-rn", "TODO", "."},
		{"rg", "-n", "TODO", "."},
		{"rg", "TODO", "."},
	} {
		if p, ok := Analyze(argv); !ok || p.Name != "grep" {
			t.Fatalf("%v should plan: %v %q", argv, ok, p.Name)
		}
	}
}

// ── find / fd ─────────────────────────────────────────────────────────────

func TestReduceFindGroupsByDirectory(t *testing.T) {
	raw := "./api/file0.go\n./api/file1.go\n./api/file2.go\n./core/file0.go\n./core/file1.go\n"
	res := ReduceForTest("find", []byte(raw))
	if !strings.Contains(res.Text, "./api/ file0.go file1.go file2.go") {
		t.Fatalf("api group wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "./core/ file0.go file1.go") {
		t.Fatalf("core group wrong:\n%s", res.Text)
	}
	// Every name survives.
	for _, n := range []string{"file0.go", "file1.go", "file2.go"} {
		if !strings.Contains(res.Text, n) {
			t.Fatalf("name dropped: %s", n)
		}
	}
}

func TestReduceFindRejectsErrors(t *testing.T) {
	raw := "./api/file0.go\nfind: 'missing': No such file or directory\n"
	if r := ReduceForTest("find", []byte(raw)); r.Text != "" {
		t.Fatalf("find error output was regrouped: %q", r.Text)
	}
	withPath := "./api/file0.go\n/usr/bin/find: 'missing': No such file or directory\n"
	if r := ReduceForTest("find", []byte(withPath)); r.Text != "" {
		t.Fatalf("find error with full path was regrouped: %q", r.Text)
	}
}

func TestReduceFindRejectsSpaces(t *testing.T) {
	raw := "./api/a b.go\n./api/c.go\n"
	if r := ReduceForTest("find", []byte(raw)); r.Text != "" {
		t.Fatalf("a name with a space must refuse: %q", r.Text)
	}
}

func TestPlanFindRefusesActions(t *testing.T) {
	for _, argv := range [][]string{
		{"find", ".", "-name", "*.go", "-print0"},
		{"find", ".", "-exec", "grep", "x", "{}", ";"},
		{"find", ".", "-ls"},
		{"find", ".", "-printf", "%p\n"},
	} {
		if p, ok := Analyze(argv); ok {
			t.Fatalf("%v must not be claimed (got %q)", argv, p.Name)
		}
	}
	if p, ok := Analyze([]string{"find", ".", "-name", "*.go"}); !ok || p.Name != "find" {
		t.Fatalf("plain find should plan: %v %q", ok, p.Name)
	}
}
