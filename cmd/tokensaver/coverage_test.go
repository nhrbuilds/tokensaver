package main

// The coverage audit table in benchmarks/COVERAGE.md is computed from the
// real decision pipeline, not from a hand-written list: an analyzer when one
// claims the command, a builtin filter otherwise, the generic condenser for a
// known verbose family, and passthrough when nothing covers the command.
// Regenerate it with:
//
//	go test ./cmd/tokensaver -run TestCoverageAudit -update

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"tokensaver/internal/analyze"
	"tokensaver/internal/evidence"
	"tokensaver/internal/filters"
	"tokensaver/internal/guard"
	"tokensaver/internal/run"
)

// coverageCases names the command families the project plan lists, with one
// representative command line each. fixture names a capture under
// benchmarks/coverage when one exists.
var coverageCases = []struct {
	family, command string
	argv            []string
	fixture         string
}{
	{"git", "git status", []string{"git", "status"}, ""},
	{"git", "git log", []string{"git", "log"}, ""},
	{"git", "git diff", []string{"git", "diff"}, ""},
	{"git", "git show HEAD", []string{"git", "show", "HEAD"}, ""},
	{"git", "git blame src/a.go", []string{"git", "blame", "src/a.go"}, ""},

	{"js/ts", "npm install", []string{"npm", "install"}, ""},
	{"js/ts", "tsc", []string{"tsc"}, ""},
	{"js/ts", "eslint src", []string{"eslint", "src"}, ""},
	{"js/ts", "jest", []string{"jest"}, ""},
	{"js/ts", "vitest", []string{"vitest"}, ""},
	{"js/ts", "playwright test", []string{"playwright", "test"}, ""},
	{"js/ts", "next build", []string{"next", "build"}, ""},

	{"python", "pytest", []string{"pytest"}, "pytest-collection.out"},
	{"python", "python -m unittest -v tests", []string{"python", "-m", "unittest", "-v", "tests"}, ""},
	{"python", "mypy src", []string{"mypy", "src"}, "mypy.out"},
	{"python", "ruff check", []string{"ruff", "check"}, ""},
	{"python", "pip install -r requirements.txt", []string{"pip", "install", "-r", "requirements.txt"}, ""},
	{"python", "poetry install", []string{"poetry", "install"}, ""},

	{"go", "go build ./...", []string{"go", "build", "./..."}, ""},
	{"go", "go test -v ./...", []string{"go", "test", "-v", "./..."}, ""},
	{"go", "go vet ./...", []string{"go", "vet", "./..."}, ""},
	{"go", "go mod tidy", []string{"go", "mod", "tidy"}, ""},
	{"go", "golangci-lint run", []string{"golangci-lint", "run"}, ""},

	{"rust", "cargo build", []string{"cargo", "build"}, ""},
	{"rust", "cargo test", []string{"cargo", "test"}, ""},
	{"rust", "cargo clippy", []string{"cargo", "clippy"}, ""},

	{"php", "phpunit", []string{"phpunit"}, ""},
	{"php", "composer install", []string{"composer", "install"}, ""},

	{"ruby", "rspec", []string{"rspec"}, ""},
	{"ruby", "rubocop", []string{"rubocop"}, ""},
	{"ruby", "bundle install", []string{"bundle", "install"}, ""},

	{"java/kotlin/android", "mvn test", []string{"mvn", "test"}, "maven-build.out"},
	{"java/kotlin/android", "gradle test", []string{"gradle", "test"}, ""},

	{"dotnet", "dotnet build", []string{"dotnet", "build"}, ""},
	{"dotnet", "dotnet test", []string{"dotnet", "test"}, ""},

	{"c/c++", "gcc -Wall -c x.c", []string{"gcc", "-Wall", "-c", "x.c"}, ""},
	{"c/c++", "clang -Wall -c x.c", []string{"clang", "-Wall", "-c", "x.c"}, ""},
	{"c/c++", "cmake --build build", []string{"cmake", "--build", "build"}, ""},
	{"c/c++", "make", []string{"make"}, ""},
	{"c/c++", "ninja", []string{"ninja"}, ""},

	{"dart/flutter", "dart analyze", []string{"dart", "analyze"}, ""},
	{"dart/flutter", "flutter test", []string{"flutter", "test"}, ""},

	{"swift", "swift build", []string{"swift", "build"}, ""},

	{"infra", "docker build .", []string{"docker", "build", "."}, ""},
	{"infra", "docker ps", []string{"docker", "ps"}, ""},
	{"infra", "docker compose ps", []string{"docker", "compose", "ps"}, ""},
	{"infra", "kubectl get pods", []string{"kubectl", "get", "pods"}, ""},
	{"infra", "kubectl logs shop", []string{"kubectl", "logs", "shop"}, ""},
	{"infra", "terraform plan", []string{"terraform", "plan"}, ""},
	{"infra", "terraform validate", []string{"terraform", "validate"}, "terraform-validate.out"},
	{"infra", "ansible-playbook site.yml", []string{"ansible-playbook", "site.yml"}, ""},

	{"shell/filesystem", "ls -la", []string{"ls", "-la"}, ""},
	{"shell/filesystem", "tree", []string{"tree"}, ""},
	{"shell/filesystem", "find . -name x", []string{"find", ".", "-name", "x"}, ""},
	{"shell/filesystem", "grep -rn x .", []string{"grep", "-rn", "x", "."}, ""},
	{"shell/filesystem", "rg x", []string{"rg", "x"}, ""},
	{"shell/filesystem", "du -sh .", []string{"du", "-sh", "."}, ""},

	{"formats", "jq . data.json", []string{"jq", ".", "data.json"}, ""},
	{"formats", "tail -n 20 access.log", []string{"tail", "-n", "20", "access.log"}, "access-log.out"},
	{"formats", "cat file.txt", []string{"cat", "file.txt"}, ""},
}

// coverageSupport returns the pipeline decision for one command line.
func coverageSupport(argv []string, reg *filters.Registry) (kind, name string) {
	if p, ok := run.PlanCommand(argv, reg, ".", false); ok && p.Name != "" {
		return "analyzer", p.Name
	}
	d := reg.Decide(argv)
	if d.Filter != nil {
		return "filter", d.Filter.Name
	}
	if d.Generic && d.Wrap {
		return "generic", ""
	}
	return "passthrough", ""
}

func TestCoverageAudit(t *testing.T) {
	root := repoRoot()
	reg := filters.BuiltinRegistry()
	if problems := reg.Problems(); len(problems) != 0 {
		t.Fatalf("builtin filters: %v", problems)
	}
	var b strings.Builder
	b.WriteString("| Family | Command | Support | Name | Fixture | Raw bytes | Returned bytes | Change |\n")
	b.WriteString("| --- | --- | --- | --- | --- | ---: | ---: | ---: |\n")
	counts := map[string]int{}
	covered := map[string]bool{}
	for _, tc := range coverageCases {
		kind, name := coverageSupport(tc.argv, reg)
		counts[kind]++
		injected := false
		if kind == "analyzer" {
			if plan, ok := run.PlanCommand(tc.argv, reg, ".", false); ok {
				injected = !slices.Equal(plan.Argv, tc.argv)
			}
		}
		fixture, rawBytes, returned, change := "-", "-", "-", "-"
		if tc.fixture != "" {
			covered[tc.fixture] = true
			data, err := os.ReadFile(filepath.Join(root, "benchmarks", "coverage", tc.fixture))
			if err != nil {
				t.Fatal(err)
			}
			fixture = tc.fixture
			rawBytes = fmt.Sprint(len(data))
			if kind == "analyzer" {
				res := analyze.ReduceForTest(name, data)
				if res.Text == "" {
					t.Fatalf("%s: analyzer %s did not recognise its fixture", tc.fixture, name)
				}
				if len(res.Text) > len(data) {
					t.Fatalf("%s: reduction grew (%d > %d)", tc.fixture, len(res.Text), len(data))
				}
				// An analyzer that rewrites the command reads a machine
				// report instead of the human text; the runner renders that
				// through emitMachine, so the text-view guard does not apply.
				if !injected && guard.Hides(data, []byte(res.Text)) {
					t.Fatalf("%s: analyzer %s hid a diagnostic", tc.fixture, name)
				}
				status := res.Evidence(data)
				if !injected && res.Cut && !status.Recoverable && status.Warning() == "" {
					t.Fatalf("%s: cut view without recoverability must warn: %+v", tc.fixture, status)
				}
				if status.Class != evidence.EvidencePreserving {
					t.Fatalf("%s: class %v", tc.fixture, status.Class)
				}
				returned = fmt.Sprint(len(res.Text))
				change = fmt.Sprintf("%+.1f%%", 100*float64(len(res.Text)-len(data))/float64(len(data)))
			}
		}
		nameCell := name
		if nameCell == "" {
			nameCell = "-"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s | %s | %s | %s |\n",
			tc.family, strings.ReplaceAll(tc.command, "|", "\\|"), kind, nameCell, fixture, rawBytes, returned, change)
	}
	// Every capture in benchmarks/coverage must be named by a case above.
	entries, err := os.ReadDir(filepath.Join(root, "benchmarks", "coverage"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !covered[e.Name()] {
			t.Fatalf("benchmarks/coverage/%s is not part of the audit", e.Name())
		}
	}
	fmt.Fprintf(&b, "\nSupport counts: %d analyzer, %d filter, %d generic, %d passthrough.\n",
		counts["analyzer"], counts["filter"], counts["generic"], counts["passthrough"])

	path := filepath.Join(root, "benchmarks", "COVERAGE.md")
	start, end, err := coverageBounds(path)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if *updateTable {
		out := string(data[:start]) + b.String() + string(data[end:])
		if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want := string(data[start:end]); want != b.String() {
		t.Errorf("coverage table in benchmarks/COVERAGE.md is stale; run `go test ./cmd/tokensaver -run TestCoverageAudit -update`\n--- want ---\n%s\n--- got ---\n%s", b.String(), want)
	}
	// The plan's priority commands must not be passthrough.
	for _, argv := range [][]string{{"mvn", "test"}, {"mypy", "src"}, {"pytest"}, {"terraform", "validate"}} {
		if kind, _ := coverageSupport(argv, reg); kind == "passthrough" {
			t.Errorf("%v has no coverage", argv)
		}
	}
}

func coverageBounds(path string) (int, int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, 0, err
	}
	const begin = "<!-- BEGIN GENERATED: coverage table -->\n"
	const endMark = "<!-- END GENERATED: coverage table -->\n"
	start := strings.Index(string(data), begin)
	if start < 0 {
		return 0, 0, fmt.Errorf("COVERAGE.md has no %q marker", begin)
	}
	end := strings.Index(string(data), endMark)
	if end < 0 || end < start {
		return 0, 0, fmt.Errorf("COVERAGE.md has no %q marker", endMark)
	}
	return start + len(begin), end, nil
}
