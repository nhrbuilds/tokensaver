package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/filters"
)

// runCLI runs an in-process command and returns what it printed on stdout.
func runCLI(t *testing.T, fn func() error) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r)
		done <- buf.String()
	}()
	err = fn()
	w.Close()
	os.Stdout = old
	out := <-done
	if err != nil {
		t.Fatalf("command failed: %v (output %q)", err, out)
	}
	return out
}

func testProject(t *testing.T) (home, dir string) {
	t.Helper()
	home = tempHome(t)
	dir = t.TempDir()
	t.Chdir(dir)
	return home, dir
}

func TestFiltersListShowsBuiltins(t *testing.T) {
	testProject(t)
	out := runCLI(t, func() error { return filtersCommand([]string{"list"}) })
	for _, name := range []string{"make", "shellcheck", "terraform-plan", "ps", "df"} {
		if !strings.Contains(out, name) {
			t.Errorf("list output missing %q:\n%s", name, out)
		}
	}
	if !strings.Contains(out, "builtin") {
		t.Errorf("list output missing source column:\n%s", out)
	}
}

func TestFiltersListReportsProblemsAndWarnings(t *testing.T) {
	_, dir := testProject(t)
	good := filepath.Join(dir, ".tokensaver", "filters.toml")
	if err := os.MkdirAll(filepath.Dir(good), 0700); err != nil {
		t.Fatal(err)
	}
	content := `
[filters.make]
description = "project make"
match_command = '^make\b'
[[tests.make]]
name = "keeps the last lines"
input = "a\nb"
expected = "a\nb"
`
	if err := os.WriteFile(good, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	// Grant trust so the project file actually loads and shadows the
	// builtin make filter.
	trustDir, err := filters.DefaultTrustDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (filters.Trust{Dir: trustDir}).Grant(dir, []byte(content)); err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, func() error { return filtersCommand([]string{"list"}) })
	if !strings.Contains(out, "filter make from project shadows the builtin filter of the same name") {
		t.Errorf("expected a shadowing warning:\n%s", out)
	}
	if !strings.Contains(out, "project make") {
		t.Errorf("project filter not loaded:\n%s", out)
	}
}

func TestFiltersShow(t *testing.T) {
	testProject(t)
	out := runCLI(t, func() error { return filtersCommand([]string{"show", "shellcheck"}) })
	for _, want := range []string{"name: shellcheck", "source: builtin", "match_command:", "inline tests:"} {
		if !strings.Contains(out, want) {
			t.Errorf("show output missing %q:\n%s", want, out)
		}
	}
	if err := filtersCommand([]string{"show", "no-such-filter"}); err == nil {
		t.Error("unknown filter must fail")
	}
}

func TestFiltersTest(t *testing.T) {
	testProject(t)
	out := runCLI(t, func() error { return filtersCommand([]string{"test", "make"}) })
	if !strings.Contains(out, "passed") {
		t.Errorf("expected a pass count:\n%s", out)
	}
	if err := filtersCommand([]string{"test", "no-such-filter"}); err != nil {
		t.Errorf("a filter with no tests is not an error: %v", err)
	}
}

func TestFiltersExplain(t *testing.T) {
	testProject(t)
	out := runCLI(t, func() error {
		return filtersCommand([]string{"explain", "--", "a=1 git status"})
	})
	for _, want := range []string{
		"effective words: [git status]",
		"verbose command family",
		"skipped before the command: [a=1]",
		"rewritten: a=1 tokensaver run git status",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("explain output missing %q:\n%s", want, out)
		}
	}
}

func TestFiltersExplainFilterMatch(t *testing.T) {
	_, dir := testProject(t)
	good := filepath.Join(dir, ".tokensaver", "filters.toml")
	if err := os.MkdirAll(filepath.Dir(good), 0700); err != nil {
		t.Fatal(err)
	}
	content := `
[filters.mine]
description = "matches anything"
match_command = "^mytool"
[[tests.mine]]
name = "identity"
input = "hello"
expected = "hello"
`
	if err := os.WriteFile(good, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	trustDir, err := filters.DefaultTrustDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (filters.Trust{Dir: trustDir}).Grant(dir, []byte(content)); err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, func() error {
		return filtersCommand([]string{"explain", "--", "mytool run"})
	})
	if !strings.Contains(out, "filter: mine") || !strings.Contains(out, "from project") {
		t.Errorf("explain did not report the filter:\n%s", out)
	}
}

func TestTrustGrantListRevoke(t *testing.T) {
	home, dir := testProject(t)
	dir = canonicalDir(t, dir)
	file := filepath.Join(dir, ".tokensaver", "filters.toml")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[filters.x]\ndescription=\"d\"\nmatch_command='^x'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = home
	runCLI(t, func() error { return trustCommand([]string{dir}) })
	out := runCLI(t, func() error { return trustCommand([]string{dir}) })
	if !strings.Contains(out, "already trusted") {
		t.Errorf("second grant should report already trusted:\n%s", out)
	}
	out = runCLI(t, func() error { return trustCommand([]string{"--list"}) })
	if !strings.Contains(out, dir) {
		t.Errorf("list missing the granted directory:\n%s", out)
	}
	runCLI(t, func() error { return trustCommand([]string{"--revoke", dir}) })
	out = runCLI(t, func() error { return trustCommand([]string{"--list"}) })
	if strings.Contains(out, dir) {
		t.Errorf("directory still listed after revoke:\n%s", out)
	}
	// Revoking an untrusted directory is a clear error, not a silent no-op.
	if err := trustCommand([]string{"--revoke", dir}); err == nil {
		t.Error("revoking an untrusted directory must fail")
	}
}

func TestTrustWithoutProjectFile(t *testing.T) {
	testProject(t)
	empty := t.TempDir()
	if err := trustCommand([]string{empty}); err == nil {
		t.Error("granting trust without a filter file must fail")
	}
}

func TestTrustDefaultsToWorkingDirectory(t *testing.T) {
	_, dir := testProject(t)
	file := filepath.Join(dir, ".tokensaver", "filters.toml")
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("[filters.x]\ndescription=\"d\"\nmatch_command='^x'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, func() error { return trustCommand(nil) })
	if !strings.Contains(out, "granted trust for") {
		t.Errorf("default directory grant failed:\n%s", out)
	}
}

func TestFiltersCommandBadSubcommand(t *testing.T) {
	if err := filtersCommand([]string{"frobnicate"}); err == nil {
		t.Error("unknown subcommand must fail")
	}
	if err := filtersCommand(nil); err == nil {
		t.Error("missing subcommand must fail")
	}
	if err := filtersCommand([]string{"show"}); err == nil {
		t.Error("show without a name must fail")
	}
}
