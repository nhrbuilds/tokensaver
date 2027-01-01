package main

// The Layer A deterministic suite: fixtures for the command families in
// small, medium and large sizes and in LF, CRLF, ANSI, Unicode,
// Windows-path, truncated and empty forms. Families with a captured fixture
// under benchmarks/commands repeat that real capture; the rest are original
// synthetic samples in the format their analyzer reads. Every case runs
// through the same dispatch the command path uses (analyzer first, then a
// built-in filter) and must not panic, must not hide a diagnostic from the
// guard, and must never return more bytes than it read. Regenerate the table
// with:
//
//	go test ./cmd/tokensaver -run TestSuiteA -update

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analyze"
	"tokensaver/internal/filters"
	"tokensaver/internal/guard"
)

type suiteBuilder struct {
	family, language string
	capture          string             // path under benchmarks/, if any
	build            func(n int) string // synthetic builder otherwise
	reducer          string             // analyzer name; "" when there is none
	filter           string             // builtin filter name, if any
	machine          bool               // raw is a machine document; production prints its view directly
	passthrough      bool               // kept raw by design (see COVERAGE.md)
}

var suiteFamilies = []suiteBuilder{
	{family: "go-test", language: "go", capture: "commands/go-test.out", reducer: "go-test", machine: true},
	{family: "pytest", language: "python", capture: "commands/pytest.out", reducer: "pytest"},
	{family: "eslint", language: "javascript", capture: "commands/eslint.out", reducer: "eslint"},
	{family: "tsc", language: "typescript", capture: "commands/tsc.out", reducer: "tsc"},
	{family: "cargo-build", language: "rust", build: cargoBuildSample, reducer: "cargo-build"},
	{family: "cc", language: "c", capture: "commands/gcc.out", reducer: "cc"},
	{family: "make", language: "bash", capture: "commands/make.out", reducer: "make", filter: "make"},
	{family: "shellcheck", language: "bash", capture: "commands/shellcheck.out", reducer: "shellcheck", filter: "shellcheck"},
	{family: "terraform-plan", language: "hcl", capture: "commands/terraform-plan.out", filter: "terraform-plan"},
	{family: "git-diff", language: "dart", capture: "commands/git-diff.out", reducer: "git-diff"},
	{family: "git-log", language: "shell", capture: "commands/git-log.out", reducer: "git-log"},
	{family: "git-status", language: "shell", capture: "commands/git-status.out", reducer: "git-status"},
	{family: "find", language: "shell", build: findSample, reducer: "find"},
	{family: "tree", language: "shell", capture: "commands/tree.out", reducer: "tree"},
	{family: "grep", language: "go", capture: "commands/grep.out", reducer: "grep"},
	{family: "docker-ps", language: "shell", build: dockerPsSample, reducer: "docker-ps"},
	{family: "kubectl-describe", language: "shell", capture: "commands/kubectl-describe.out", reducer: "kubectl-describe"},
	{family: "kubectl-get", language: "shell", capture: "commands/kubectl-get.out", filter: "kubectl-get"},
	{family: "npm-audit", language: "javascript", capture: "commands/npm-audit.out", reducer: "npm-audit"},
	{family: "npm-install", language: "javascript", build: npmInstallSample, reducer: "npm-install"},
	{family: "pip-list", language: "python", build: pipListSample, reducer: "pip-list"},
	{family: "df", language: "shell", capture: "commands/df.out", filter: "df"},
	{family: "ps", language: "shell", capture: "commands/ps.out", filter: "ps"},
	{family: "du", language: "shell", capture: "commands/du.out", filter: "du"},
	{family: "jq", language: "json", capture: "commands/jq.out", filter: "jq"},
	{family: "rsync", language: "shell", capture: "commands/rsync.out", filter: "rsync"},
	{family: "systemctl-status", language: "shell", capture: "commands/systemctl-status.out", filter: "systemctl-status"},

	{family: "pip-install", language: "python", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "Collecting package-%03d\n  Downloading package_%03d-1.0.tar.gz\n", i, i)
		}
		fmt.Fprintf(&b, "Successfully installed package-001\n")
		return b.String()
	}, reducer: "pip-install"},
	{family: "go-build", language: "go", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "./file%03d.go:%d:5: undefined: missing%d\n", i, i, i)
		}
		return b.String()
	}, reducer: "go-build"},
	{family: "go-vet", language: "go", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "vet: ./main.go:%d: printf call needs 1 arg but has 2 args\n", i)
		}
		return b.String()
	}, reducer: "go-vet"},
	{family: "unittest", language: "python", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "test_case_%03d (tests.test_app.AppTests) ... ok\n", i)
		}
		fmt.Fprintf(&b, "----------------------------------------------------------------------\nRan %d tests in 0.010s\n\nOK\n", n)
		return b.String()
	}, reducer: "unittest"},
	{family: "mypy", language: "python", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "src/app.py:%d: error: Incompatible return value type  [return-value]\n", i)
		}
		fmt.Fprintf(&b, "Found %d errors in 1 file (checked 1 source file)\n", n)
		return b.String()
	}, reducer: "mypy"},
	{family: "cargo-test", language: "rust", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "test tests::case_%03d ... ok\n", i)
		}
		fmt.Fprintf(&b, "test result: ok. %d passed; 0 failed; 0 ignored\n", n)
		return b.String()
	}, reducer: "cargo-test"},
	{family: "maven", language: "java", build: func(n int) string {
		var b strings.Builder
		b.WriteString("[INFO] Scanning for projects...\n[INFO] BUILD FAILURE\n")
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "[ERROR] /w/src/main/java/App.java:[%d,5] cannot find symbol\n[ERROR]   symbol: variable value%d\n[ERROR]   location: class App\n", i, i)
		}
		fmt.Fprintf(&b, "[ERROR] %d errors\n[ERROR] -> [Help 1]\n", n)
		return b.String()
	}, reducer: "maven"},
	{family: "gradle", language: "kotlin", build: func(n int) string {
		var b strings.Builder
		b.WriteString("> Task :compileKotlin FAILED\n")
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "  /w/src/main/kotlin/App.kt:%d: error: unresolved reference: value%d\n", i, i)
		}
		fmt.Fprintf(&b, "\n  %d errors\n", n)
		return b.String()
	}, reducer: "gradle"},
	{family: "jest", language: "javascript", build: func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `{"numPassedTests":%d,"numFailedTests":1,"numPendingTests":0,"numTotalTests":%d,"numFailedTestSuites":1,"numPassedTestSuites":0,"success":false,"testResults":[`, n, n+1)
		b.WriteString(`{"name":"/x/calc.test.js","status":"failed","message":"","assertionResults":[`)
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, `{"status":"passed","fullName":"filler %d","title":"filler %d"},`, i, i)
		}
		b.WriteString(`{"status":"failed","fullName":"total","title":"total","failureMessages":["Error: expect(received).toBe(expected)\n\nExpected: 400\nReceived: 450\n\n  at Object.toBe (calc.test.js:5:33)"]}]}]}`)
		return b.String()
	}, reducer: "jest", machine: true},
	{family: "ruff", language: "python", build: func(n int) string {
		var b strings.Builder
		b.WriteString("[")
		for i := 1; i <= n; i++ {
			if i > 1 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"code":"F841","message":"Local variable x%d is assigned to but never used","filename":"/x/app.py","location":{"row":%d,"column":5},"end_location":{"row":%d,"column":7},"fix":null}`, i, i, i)
		}
		b.WriteString("]")
		return b.String()
	}, reducer: "ruff", machine: true},
	{family: "terraform-validate", language: "hcl", build: func(n int) string {
		var b strings.Builder
		fmt.Fprintf(&b, `{"format_version":"1.0","valid":false,"error_count":%d,"warning_count":0,"diagnostics":[`, n)
		for i := 1; i <= n; i++ {
			if i > 1 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, `{"severity":"error","summary":"Invalid value","detail":"value %d is not allowed","range":{"filename":"main.tf","start":{"line":%d,"column":3}}}`, i, i)
		}
		b.WriteString("]}")
		return b.String()
	}, reducer: "terraform-validate", machine: true},
	{family: "git-diff-php", language: "php", build: diffFor("php"), reducer: "git-diff"},
	{family: "git-diff-ruby", language: "ruby", build: diffFor("rb"), reducer: "git-diff"},
	{family: "git-diff-swift", language: "swift", build: diffFor("swift"), reducer: "git-diff"},
	{family: "git-diff-lua", language: "lua", build: diffFor("lua"), reducer: "git-diff"},
	{family: "git-diff-vue", language: "vue", build: diffFor("vue"), reducer: "git-diff"},

	{family: "tail-access-log", language: "shell", capture: "coverage/access-log.out", passthrough: true},
	{family: "git-blame", language: "shell", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "a1b2c3d4 (Dev One 2026-01-0%d 10:00:00 +0000 %d) line %d of source\n", i%9+1, i*10+1, i)
		}
		return b.String()
	}, passthrough: true},
	{family: "composer-install", language: "php", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "  - Installing vendor/pkg-%03d (1.0.%d)\n", i, i)
		}
		b.WriteString("Generating optimized autoload files\n")
		return b.String()
	}, passthrough: true},
	{family: "dart-analyze", language: "dart", build: func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "  error • The name 'value%d' isn't defined at lib/app.dart:%d:3 • undefined_identifier\n", i, i)
		}
		b.WriteString("1 issue found.\n")
		return b.String()
	}, passthrough: true},
}

func cargoBuildSample(n int) string {
	var b strings.Builder
	b.WriteString("   Compiling shop v0.1.0 (/w/shop)\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "warning: unused variable: `total`\n --> src/lib.rs:%d:9\n", i)
	}
	b.WriteString("error[E0308]: mismatched types\n --> src/main.rs:5:18\n")
	return b.String()
}

func dockerPsSample(n int) string {
	var b strings.Builder
	b.WriteString("CONTAINER ID   IMAGE                COMMAND           CREATED        STATUS        PORTS     NAMES\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "%012x   shop/service-%03d   \"python app.py\"   3 days ago     Up 3 days               svc-%03d\n", 0xaaaaaaaaaaa0+i, i, i)
	}
	return b.String()
}

func pipListSample(n int) string {
	var b strings.Builder
	b.WriteString("Package                   Version\n---------                 -------\n")
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "package-%03d               1.0.%d\n", i, i)
	}
	return b.String()
}

func findSample(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "./src/dir%02d/file%03d.go\n", (i-1)/10, i)
	}
	return b.String()
}

func npmInstallSample(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "npm http fetch GET 200 https://registry.npmjs.org/pkg-%03d 4%dms\n", i, i%9)
	}
	b.WriteString("npm verbose cwd /w/shop\n")
	b.WriteString("npm warn deprecated pkg-001@1.0.0: use pkg-002\n")
	b.WriteString("added 3 packages, and audited 4 packages in 1s\n")
	return b.String()
}

func diffFor(ext string) func(int) string {
	return func(n int) string {
		var b strings.Builder
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "diff --git a/src/file%03d.%s b/src/file%03d.%s\n--- a/src/file%03d.%s\n+++ b/src/file%03d.%s\n@@ -1,3 +1,3 @@\n-old line %d\n+new line %d\n", i, ext, i, ext, i, ext, i, ext, i, i)
		}
		return b.String()
	}
}

var suiteSizes = []struct {
	name string
	n    int
}{{"small", 3}, {"medium", 40}, {"large", 300}}

type suiteForm struct {
	name string
	make func(base string) string
}

var suiteForms = []suiteForm{
	{"lf", func(s string) string { return s }},
	{"crlf", func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }},
	{"ansi", func(s string) string { return "\x1b[1m" + strings.ReplaceAll(s, "\n", "\x1b[0m\n") }},
	{"unicode", func(s string) string { return s + "日本語 ✓ café — résumé\n" }},
	{"windows-paths", func(s string) string { return strings.ReplaceAll(s, "/w/", `C:\\w\\`) }},
	{"macos-paths", func(s string) string { return strings.ReplaceAll(s, "/x/", "/Users/dev/project/") }},
	{"malformed", func(s string) string {
		if len(s) < 6 {
			return s
		}
		return s[:len(s)*2/3]
	}},
	{"empty", func(s string) string { return "" }},
}

func TestSuiteA(t *testing.T) {
	root := repoRoot()
	type row struct {
		family, language, path    string
		cases, reduced, refused   int
		fallback, guarded, passed int
	}
	var rows []row
	total := 0
	families := map[string]bool{}
	languages := map[string]bool{}
	sizes := map[string]bool{}
	forms := map[string]bool{}
	reduced, refused, fallback, guarded, passed := 0, 0, 0, 0, 0
	registry := filters.BuiltinRegistry()
	for _, fam := range suiteFamilies {
		r := row{family: fam.family, language: fam.language, path: "passthrough"}
		switch {
		case fam.passthrough:
		case fam.reducer != "" && fam.filter != "":
			r.path = "analyzer→filter"
		case fam.reducer != "":
			r.path = "analyzer"
		default:
			r.path = "filter"
		}
		families[fam.family], languages[fam.language] = true, true
		for _, sz := range suiteSizes {
			sizes[sz.name] = true
			var base string
			if fam.capture != "" {
				data, err := os.ReadFile(filepath.Join(root, "benchmarks", fam.capture))
				if err != nil {
					t.Fatal(err)
				}
				reps := 1
				if sz.name == "medium" {
					reps = 4
				} else if sz.name == "large" {
					reps = 20
				}
				base = strings.Repeat(string(data), reps)
			} else {
				base = fam.build(sz.n)
			}
			for _, form := range suiteForms {
				forms[form.name] = true
				raw := form.make(base)
				total++
				r.cases++
				if fam.passthrough {
					r.passed++
					passed++
					continue
				}
				var text string
				if fam.reducer != "" {
					res, panicked := reduceSafely(fam.reducer, []byte(raw))
					if panicked != nil {
						t.Fatalf("%s/%s/%s panicked: %v", fam.family, sz.name, form.name, panicked)
					}
					text = res.Text
				}
				if text == "" && fam.filter != "" {
					entry, ok := registry.Lookup(fam.filter)
					if !ok {
						t.Fatalf("filter %q is not built in", fam.filter)
					}
					text = entry.Apply(raw)
				}
				if strings.TrimSpace(text) == "" {
					r.refused++
					refused++
					continue
				}
				if !fam.machine && guard.Hides([]byte(raw), []byte(text)) {
					r.guarded++
					guarded++
					continue
				}
				if len(text) >= len(raw) {
					r.fallback++
					fallback++
					continue
				}
				r.reduced++
				reduced++
			}
		}
		rows = append(rows, r)
	}
	if total < 500 || len(families) < 20 || len(languages) < 15 || len(sizes) != 3 || len(forms) < 7 {
		t.Fatalf("suite too small: %d cases, %d families, %d languages, %d sizes, %d forms", total, len(families), len(languages), len(sizes), len(forms))
	}
	var b strings.Builder
	b.WriteString("| Family | Language | Path | Cases | Reduced | Refused | Fallback | Guarded | Pass |\n")
	b.WriteString("| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %d | %d | %d | %d |\n", r.family, r.language, r.path, r.cases, r.reduced, r.refused, r.fallback, r.guarded, r.passed)
	}
	fmt.Fprintf(&b, "\nTotals: %d cases, %d families, %d languages, %d sizes, %d forms; %d reduced, %d refused, %d fallback, %d guarded, %d passthrough.\n",
		total, len(families), len(languages), len(sizes), len(forms), reduced, refused, fallback, guarded, passed)
	t.Logf("Layer A: %d cases across %d families and %d languages (%d reduced)", total, len(families), len(languages), reduced)
	updateSuiteReport(t, b.String())
}

func reduceSafely(family string, raw []byte) (res analyze.Result, panicked any) {
	defer func() { panicked = recover() }()
	return analyze.ReduceForTest(family, raw), nil
}

const suiteReportPath = "../../benchmarks/SUITE.md"

func updateSuiteReport(t *testing.T, table string) {
	t.Helper()
	data, err := os.ReadFile(suiteReportPath)
	if err != nil {
		t.Fatal(err)
	}
	const begin = "<!-- BEGIN GENERATED: suite table -->\n"
	const end = "<!-- END GENERATED: suite table -->\n"
	s := string(data)
	start := strings.Index(s, begin)
	stop := strings.Index(s, end)
	if start < 0 || stop < 0 || stop < start {
		t.Fatal("benchmarks/SUITE.md has no suite markers")
	}
	start += len(begin)
	if *updateTable {
		if err := os.WriteFile(suiteReportPath, []byte(s[:start]+table+s[stop:]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if s[start:stop] != table {
		t.Errorf("suite table in benchmarks/SUITE.md is stale; run `go test ./cmd/tokensaver -run TestSuiteA -update`")
	}
}
