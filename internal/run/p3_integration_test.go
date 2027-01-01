package run

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// needGit skips on a machine without git.
func needGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("no git: %v", err)
	}
}

// gitRepo makes a repository with several commits whose bodies are long enough
// that collapsing them is a real reduction, and a dirty tree.
func gitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@e", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@e")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	// Enough files and commits that both git log and git status exceed the
	// small-output passthrough threshold, so the analyzer is actually tried.
	for f := 0; f < 12; f++ {
		name := "file" + itoaTest(f) + ".txt"
		if err := os.WriteFile(filepath.Join(dir, name), []byte("one\n"), 0600); err != nil {
			t.Fatal(err)
		}
		run("add", name)
		run("commit", "-q", "-m", "Commit "+itoaTest(f),
			"-m", "A body paragraph that a reader would want in recall but not in the compact view, repeated for length.")
	}
	if err := os.WriteFile(filepath.Join(dir, "file0.txt"), []byte("one\ntwo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// git log collapses to one block per commit but keeps every commit and offers
// recall for the bodies.
func TestRunGitLogAnalyzer(t *testing.T) {
	needGit(t)
	dir := gitRepo(t)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"git", "log"}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "git-log" {
		t.Fatalf("git log should use the git-log analyzer, got %q", s.Filter)
	}
	body := out.String()
	if !strings.Contains(body, "Commit 11") || !strings.Contains(body, "Commit 0") {
		t.Fatalf("git log summary dropped a commit:\n%s", body)
	}
	if strings.Contains(body, "A body paragraph that a reader") {
		t.Fatalf("git log body was kept:\n%s", body)
	}
	if !s.Stored || s.ID == "" {
		t.Fatalf("a collapsed log must offer recall: %+v", s)
	}
	_, raw, err := o.Store.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "A body paragraph that a reader") {
		t.Fatal("the recall entry lost the body")
	}
}

// An oneline log is a detail the user asked for and must not be touched.
func TestRunGitLogOnelineUntouched(t *testing.T) {
	needGit(t)
	dir := gitRepo(t)
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	want := "Commit 0"
	cmd := exec.Command("git", "log", "--oneline")
	cmd.Dir = dir
	rawBytes, _ := cmd.Output()
	if _, err := Command(context.Background(), []string{"git", "log", "--oneline"}, o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), want) {
		t.Fatalf("oneline log lost its subject:\n%s", out.String())
	}
	// Byte-identical passthrough for a small log.
	if len(rawBytes) > rawThreshold && out.String() != string(rawBytes) {
		t.Fatalf("oneline log was altered:\n got %q\nwant %q", out.String(), string(rawBytes))
	}
}

// git status drops only the advice lines and keeps every path.
func TestRunGitStatusAnalyzer(t *testing.T) {
	needGit(t)
	dir := gitRepo(t)
	// More files than git log's fixture, so the status output is well above
	// the small-output passthrough threshold and the analyzer is exercised.
	for f := 0; f < 40; f++ {
		if err := os.WriteFile(filepath.Join(dir, "new"+itoaTest(f)+".txt"), []byte("x\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Also modify a tracked file, so both sections appear.
	if err := os.WriteFile(filepath.Join(dir, "file1.txt"), []byte("changed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	if _, err := Command(context.Background(), []string{"git", "status"}, o); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if !strings.Contains(body, "file1.txt") {
		t.Fatalf("git status dropped the tracked change:\n%s", body)
	}
	if !strings.Contains(body, "new0.txt") {
		t.Fatalf("git status dropped the untracked file:\n%s", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "(use \"git") {
			t.Fatalf("advice line kept: %q", line)
		}
	}
}

// grep grouping keeps every match, unlike a line-capping filter.
func TestRunGrepAnalyzerKeepsEveryMatch(t *testing.T) {
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skipf("no grep: %v", err)
	}
	dir := t.TempDir()
	var b strings.Builder
	// Many files, each with many matches, so a cap would visibly drop some.
	for f := 0; f < 6; f++ {
		sub := filepath.Join(dir, "pkg"+string(rune('a'+f)))
		if err := os.MkdirAll(sub, 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 20; i++ {
			b.Reset()
			b.WriteString("NEEDLE at line\n")
			path := filepath.Join(sub, "f"+itoaTest(i)+".txt")
			if err := os.WriteFile(path, []byte(strings.Repeat("filler\n", i)+"NEEDLE here\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	s, err := Command(context.Background(), []string{"grep", "-rn", "NEEDLE", "."}, o)
	if err != nil {
		t.Fatal(err)
	}
	if s.Filter != "grep" {
		t.Fatalf("grep should use the grep analyzer, got %q", s.Filter)
	}
	if s.Exit != 0 {
		t.Fatalf("exit %d", s.Exit)
	}
	// Every match is present: 6 files x 20 matches.
	if n := strings.Count(out.String(), "NEEDLE here"); n != 120 {
		t.Fatalf("want all 120 matches kept, got %d:\n%s", n, out.String())
	}
}

// A single-file grep result is not a path listing and must pass through
// unchanged, never regrouped into nonsense.
func TestRunGrepSingleFileUntouched(t *testing.T) {
	if _, err := exec.LookPath("grep"); err != nil {
		t.Skipf("no grep: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "one.txt")
	if err := os.WriteFile(path, []byte("alpha\nbeta NEEDLE\ngamma\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	if _, err := Command(context.Background(), []string{"grep", "-n", "NEEDLE", "one.txt"}, o); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "one.txt\n") {
		t.Fatalf("a single-file result was regrouped:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "beta NEEDLE") {
		t.Fatalf("the match was lost:\n%s", out.String())
	}
}

// find grouping keeps every path.
func TestRunFindAnalyzerKeepsEveryPath(t *testing.T) {
	if _, err := exec.Command("find", ".", "-maxdepth", "0", "-print").Output(); err != nil {
		t.Skip("requires a Unix find command, not Windows find.exe")
	}
	if _, err := exec.LookPath("find"); err != nil {
		t.Skipf("no find: %v", err)
	}
	dir := t.TempDir()
	for f := 0; f < 4; f++ {
		sub := filepath.Join(dir, "d"+itoaTest(f))
		if err := os.MkdirAll(sub, 0700); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 10; i++ {
			os.WriteFile(filepath.Join(sub, "file"+itoaTest(i)+".go"), []byte("package x\n"), 0600)
		}
	}
	t.Chdir(dir)
	o, out, _ := testOptions(t)
	if _, err := Command(context.Background(), []string{"find", ".", "-name", "*.go"}, o); err != nil {
		t.Fatal(err)
	}
	body := out.String()
	if n := strings.Count(body, ".go"); n != 40 {
		t.Fatalf("want all 40 paths kept, got %d:\n%s", n, body)
	}
}
