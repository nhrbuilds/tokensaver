package main

// The hook-path reduction table is computed from real captured fixtures
// through the same decision pipeline tokensaver run takes: an analyzer when
// one claims the command, a builtin filter otherwise, and the lossless
// generic path for everything else, with the recall hint included where the
// runner would add one. Regenerate it with:
//
//	go test ./cmd/tokensaver -run TestHookPathReductionTable -update

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
	"tokensaver/internal/run"
)

var updateTable = flag.Bool("update", false, "rewrite the hook-path reduction table in benchmarks/RESULTS.md")

// tableCases maps each fixture in benchmarks/commands to the command line
// that produced it. The path through the pipeline is decided by the
// pipeline itself, not by the table.
var tableCases = []struct {
	file    string
	command string
	argv    []string
}{
	{"df.out", "df -h", []string{"df", "-h"}},
	{"make.out", "make", []string{"make"}},
	{"ps.out", "ps aux", []string{"ps", "aux"}},
	{"shellcheck.out", "shellcheck --format=tty scripts/*.sh", []string{"shellcheck", "--format=tty", "scripts/*.sh"}},
	{"terraform-plan.out", "terraform plan", []string{"terraform", "plan"}},
	{"du.out", "du -ah dutree", []string{"du", "-ah", "dutree"}},
	{"eslint.out", "eslint violations*.js", []string{"eslint", "violations1.js", "violations2.js"}},
	{"gcc.out", "gcc -Wall -Wextra -c warn.c", []string{"gcc", "-Wall", "-Wextra", "-c", "warn.c"}},
	{"jq.out", "jq -c '.users[] | {name, email, bio, tags}' users.json", []string{"jq", "-c", ".users[] | {name, email, bio, tags}", "users.json"}},
	{"rsync.out", "rsync -av --dry-run dutree/ dst/", []string{"rsync", "-av", "--dry-run", "dutree/", "dst/"}},
	{"systemctl-status.out", "systemctl status containerd", []string{"systemctl", "status", "containerd"}},
	{"tsc.out", "tsc", []string{"tsc"}},
	{"cargo-build.out", "cargo build", []string{"cargo", "build"}},
	{"docker-ps.out", "docker ps", []string{"docker", "ps"}},
	{"git-diff.out", "git diff", []string{"git", "diff"}},
	{"git-log.out", "git log", []string{"git", "log"}},
	{"git-status.out", "git status", []string{"git", "status"}},
	{"go-test.out", "go test -v ./...", []string{"go", "test", "-v", "./..."}},
	{"grep.out", "grep -rn handleRequest src", []string{"grep", "-rn", "handleRequest", "src"}},
	{"kubectl-get.out", "kubectl get pods", []string{"kubectl", "get", "pods"}},
	{"kubectl-describe.out", "kubectl describe pod shop-api-7d9f8c6b5-x2abc", []string{"kubectl", "describe", "pod", "shop-api-7d9f8c6b5-x2abc"}},
	{"ls.out", "ls -la", []string{"ls", "-la"}},
	{"tree.out", "tree", []string{"tree"}},
	{"npm-audit.out", "npm audit", []string{"npm", "audit"}},
	{"npm-install.out", "npm install", []string{"npm", "install"}},
	{"pip-list.out", "pip list", []string{"pip", "list"}},
	{"pytest.out", "pytest", []string{"pytest"}},
}

// treeOf creates the files a grep fixture names, under a temporary directory.
func treeOf(t *testing.T, raw []byte) string {
	dir := t.TempDir()
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		name, _, _ := strings.Cut(l, ":")
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Capture statuses are part of the input. A failed reduction also includes
// the exit line the agent would see.
var captureStatus = map[string]int{
	"go-test.out": 1, "tsc.out": 2, "eslint.out": 1, "npm-audit.out": 1, "shellcheck.out": 1,
}

func TestHookPathReductionTable(t *testing.T) {
	// Resolved before any chdir, which repoRoot depends on.
	root := repoRoot()
	t.Chdir(root)
	fixtures := filepath.Join(root, "benchmarks", "commands")
	reg := filters.BuiltinRegistry()
	var b strings.Builder
	b.WriteString("| Command | Path | Raw bytes | Returned bytes | Change |\n")
	b.WriteString("| --- | --- | ---: | ---: | ---: |\n")
	store := recall.Store{Dir: filepath.Join(t.TempDir(), "recall")}
	for _, tc := range tableCases {
		raw, err := os.ReadFile(filepath.Join(fixtures, tc.file))
		if err != nil {
			t.Fatal(err)
		}
		if tc.file == "grep.out" {
			t.Chdir(treeOf(t, raw))
		}
		var output bytes.Buffer
		o := run.Options{Registry: reg, Stdout: &output, Store: store, Limits: condense.Limits{Chars: 8000, Lines: 200}}
		s, err := o.Replay(tc.argv, raw, captureStatus[tc.file])
		t.Chdir(root)
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if s.Returned != int64(output.Len()) || !s.Comparable || s.Original == 0 || s.Returned > s.Original {
			t.Fatalf("%s: invalid baseline or measured output, bytes=%d summary=%+v", tc.file, output.Len(), s)
		}
		path := s.Filter
		if bytes.Equal(output.Bytes(), raw) || path == "" {
			path = "raw"
		}
		if (tc.file == "git-status.out" || tc.file == "ls.out") && !bytes.Equal(output.Bytes(), raw) {
			t.Errorf("%s did not pass through unchanged", tc.file)
		}
		if tc.file == "pytest.out" && (!strings.Contains(output.String(), "tokensaver recall ") || s.Returned >= s.Original) {
			t.Errorf("missing pytest reduction or recall: %+v", s)
		}
		change := 100.0 * float64(s.Returned-s.Original) / float64(s.Original)
		fmt.Fprintf(&b, "| `%s` | %s | %d | %d | %+.1f%% |\n", strings.ReplaceAll(tc.command, "|", "\\|"), path, s.Original, s.Returned, change)
	}

	start, end, err := tableBounds()
	if err != nil {
		t.Fatal(err)
	}
	if *updateTable {
		data, err := os.ReadFile(resultsPath())
		if err != nil {
			t.Fatal(err)
		}
		out := string(data[:start]) + b.String() + string(data[end:])
		if err := os.WriteFile(resultsPath(), []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(resultsPath())
	if err != nil {
		t.Fatal(err)
	}
	if want := string(data[start:end]); want != b.String() {
		t.Errorf("hook-path table in benchmarks/RESULTS.md is stale; run `go test ./cmd/tokensaver -run TestHookPathReductionTable -update`\n--- want ---\n%s\n--- got ---\n%s", b.String(), want)
	}
}

func resultsPath() string { return filepath.Join(repoRoot(), "benchmarks", "RESULTS.md") }

func tableBounds() (int, int, error) {
	data, err := os.ReadFile(resultsPath())
	if err != nil {
		return 0, 0, err
	}
	const begin = "<!-- BEGIN GENERATED: hook-path table -->\n"
	const endMark = "<!-- END GENERATED: hook-path table -->\n"
	start := strings.Index(string(data), begin)
	if start < 0 {
		return 0, 0, fmt.Errorf("RESULTS.md has no %q marker", begin)
	}
	end := strings.Index(string(data), endMark)
	if end < 0 || end < start {
		return 0, 0, fmt.Errorf("RESULTS.md has no %q marker", endMark)
	}
	return start + len(begin), end, nil
}

// Locate fixtures in both Git checkouts and unpacked source archives.
func repoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("cannot locate tokensaver module")
		}
		dir = parent
	}
}
