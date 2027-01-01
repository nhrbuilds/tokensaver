package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// ── maven ─────────────────────────────────────────────────────────────────

const mavenOut = `[ERROR] COMPILATION ERROR :
[ERROR] /src/App.java:[1,65] incompatible types: java.lang.String cannot be converted to int
[ERROR] /src/App.java:[1,89] cannot find symbol
  symbol:   variable y
  location: class App
[ERROR] Failed to execute goal org.apache.maven.plugins:maven-compiler-plugin:3.16.0:compile (default-compile) on project d: Compilation failure: Compilation failure:
[ERROR] /src/App.java:[1,65] incompatible types: java.lang.String cannot be converted to int
[ERROR] /src/App.java:[1,89] cannot find symbol
[ERROR]   symbol:   variable y
[ERROR]   location: class App
[ERROR] -> [Help 1]
[ERROR]
[ERROR] To see the full stack trace of the errors, re-run Maven with the -e switch.
`

func TestReduceMavenKeepsErrors(t *testing.T) {
	res := ReduceForTest("maven", []byte(mavenOut))
	for _, needle := range []string{
		"/src/App.java:1:65: error: incompatible types: java.lang.String cannot be converted to int",
		"/src/App.java:1:89: error: cannot find symbol",
		"symbol:   variable y",
		"location: class App",
		"Failed to execute goal",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("maven summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The repeated block collapses to a count instead of appearing twice.
	if !strings.Contains(res.Text, "(×2)") {
		t.Fatalf("repeated error not folded:\n%s", res.Text)
	}
	if n := strings.Count(res.Text, "incompatible types"); n != 1 {
		t.Fatalf("error listed %d times, want 1:\n%s", n, res.Text)
	}
	// The advice footer is noise; the failed goal is not.
	if strings.Contains(res.Text, "full stack trace") {
		t.Fatalf("advice footer kept:\n%s", res.Text)
	}
}

func TestReduceMavenRejectsNonMaven(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "[INFO] Building d 1\n"} {
		if r := ReduceForTest("maven", []byte(in)); r.Text != "" {
			t.Fatalf("non-maven output claimed: %q", r.Text)
		}
	}
}

func TestPlanMaven(t *testing.T) {
	p, ok := Analyze([]string{"mvn", "compile"})
	if !ok || p.Name != "maven" {
		t.Fatalf("maven plan: %v %+v", ok, p)
	}
	if strings.Join(p.Argv, " ") != "mvn compile" {
		t.Fatalf("argv was rewritten: %q", p.Argv)
	}
	if p, ok := Analyze([]string{"gradle", "build"}); !ok || p.Name != "gradle" {
		t.Fatalf("gradle must be claimed by its own analyzer: %v %q", ok, p.Name)
	}
}

// ── gradle ────────────────────────────────────────────────────────────────

const gradleOut = `> Task :compileJava FAILED
FAILURE: Build failed with an exception.
* What went wrong:
Execution failed for task ':compileJava' (registered by plugin class 'org.gradle.api.plugins.JavaBasePlugin').
> Compilation failed; see the compiler output below.
  /src/App.java:3: error: incompatible types: String cannot be converted to int
          int x = "not an int";
                  ^
  /src/App.java:4: error: cannot find symbol
          System.out.println(y);
                             ^
    symbol:   variable y
    location: class App
  2 errors
* Try:
> Check your code and dependencies to fix the compilation error(s)
BUILD FAILED in 6s
`

func TestReduceGradleKeepsErrors(t *testing.T) {
	res := ReduceForTest("gradle", []byte(gradleOut))
	for _, needle := range []string{
		"/src/App.java:3: error: incompatible types: String cannot be converted to int",
		"/src/App.java:4: error: cannot find symbol",
		"2 errors",
		"Execution failed for task ':compileJava'",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("gradle summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The echoed source stays and the caret art is dropped.
	if !strings.Contains(res.Text, "int x = \"not an int\"") || strings.Contains(res.Text, "^") {
		t.Fatalf("source excerpt wrong:\n%s", res.Text)
	}
}

func TestReduceGradleRejectsNonGradle(t *testing.T) {
	for _, in := range []string{"", "hello world\n"} {
		if r := ReduceForTest("gradle", []byte(in)); r.Text != "" {
			t.Fatalf("non-gradle output claimed: %q", r.Text)
		}
	}
}

func TestPlanGradle(t *testing.T) {
	p, ok := Analyze([]string{"gradle", "compileJava"})
	if !ok || p.Name != "gradle" {
		t.Fatalf("gradle plan: %v %+v", ok, p)
	}
	if strings.Join(p.Argv, " ") != "gradle compileJava" {
		t.Fatalf("argv was rewritten: %q", p.Argv)
	}
}

// ── staticcheck ───────────────────────────────────────────────────────────

func TestReduceStaticcheckKeepsIssues(t *testing.T) {
	raw := "a.go:7:3: value never used (SA4006)\n" +
		"a.go:12:2: should omit comparison (S1002)\n"
	res := ReduceForTest("staticcheck", []byte(raw))
	for _, needle := range []string{"a.go:7:3: error SA4006: value never used", "a.go:12:2: error S1002: should omit comparison"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("staticcheck summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceStaticcheckFoldsRepeats(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "a.go:%d:3: value never used (SA4006)\n", i+4)
	}
	res := ReduceForTest("staticcheck", []byte(b.String()))
	if !strings.Contains(res.Text, "a.go:4-33") || !strings.Contains(res.Text, "(×30)") {
		t.Fatalf("staticcheck repeats not folded:\n%s", res.Text)
	}
}

func TestReduceStaticcheckRejectsNonStaticcheck(t *testing.T) {
	for _, in := range []string{"", "hello world\n", `{"foo":1}`, `not json`} {
		if r := ReduceForTest("staticcheck", []byte(in)); r.Text != "" {
			t.Fatalf("non-staticcheck output claimed: %q", r.Text)
		}
	}
}

func TestPlanStaticcheck(t *testing.T) {
	p, ok := Analyze([]string{"staticcheck", "./..."})
	if !ok || p.Name != "staticcheck" {
		t.Fatalf("staticcheck plan: %v %+v", ok, p)
	}
	// No flag is injected: staticcheck's text form is smaller than its JSON.
	if strings.Join(p.Argv, " ") != "staticcheck ./..." {
		t.Fatalf("argv was rewritten: %q", p.Argv)
	}
	// A user-chosen format is honored.
	if p, ok := Analyze([]string{"staticcheck", "-f", "text", "./..."}); !ok || containsArg(p.Argv, "-f=json") {
		t.Fatalf("user format must not be overridden: %v %v", ok, p.Argv)
	}
}

// ── golangci-lint ─────────────────────────────────────────────────────────

const golangciJSON = `{"Issues":[{"FromLinter":"govet","Text":"shadow of variable x","Severity":"warning","Pos":{"Filename":"a.go","Line":7,"Column":3}}],"Report":{"Linters":[]}}`

func TestReduceGolangciLintKeepsIssues(t *testing.T) {
	res := ReduceForTest("golangci-lint", []byte(golangciJSON))
	if !strings.Contains(res.Text, "1 issue(s)") {
		t.Fatalf("count line wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a.go:7:3: govet: shadow of variable x") {
		t.Fatalf("golangci-lint summary dropped the issue:\n%s", res.Text)
	}
}

func TestReduceGolangciLintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", `{"Issues":[]}`, `{"foo":1}`, `not json`} {
		if r := ReduceForTest("golangci-lint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}

func TestPlanGolangciLint(t *testing.T) {
	p, ok := Analyze([]string{"golangci-lint", "run"})
	if !ok || p.Name != "golangci-lint" {
		t.Fatalf("golangci-lint plan: %v %+v", ok, p)
	}
	if !containsArg(p.Argv, "--output.json.path=stdout") {
		t.Fatalf("golangci-lint must request the JSON report: %v", p.Argv)
	}
	if _, ok := Analyze([]string{"golangci-lint", "run", "--output.json.path=stdout"}); ok {
		t.Fatal("a user-chosen output path must be honored, not summarized")
	}
	if _, ok := Analyze([]string{"golangci-lint", "version"}); ok {
		t.Fatal("non-run subcommands take no output flag")
	}
}
