package filters

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const userFile = `[filters.make]
description = "user make"
match_command = "^make\\b"
max_lines = 3

[filters.aaa]
description = "first"
match_command = "^dup\\b"
max_lines = 1

[filters.zzz]
description = "second"
match_command = "^dup\\b"
max_lines = 2
`

const projectFile = `[filters.make]
description = "project make"
match_command = "^make\\b"
max_lines = 9

[filters.extra]
description = "project only"
match_command = "^extra\\b"
max_lines = 1
`

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestBuiltinRegistry(t *testing.T) {
	r := BuiltinRegistry()
	if p := r.Problems(); len(p) != 0 {
		t.Fatalf("builtin problems: %v", p)
	}
	entries := r.Entries()
	if len(entries) != 22 {
		t.Fatalf("expected twenty-two builtin filters, got %d", len(entries))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if seen[e.Name] {
			t.Fatalf("duplicate builtin name %s", e.Name)
		}
		seen[e.Name] = true
		if e.Source != SourceBuiltin {
			t.Fatalf("%s: source %q", e.Name, e.Source)
		}
		count := 0
		for _, tt := range r.Tests() {
			if tt.Filter == e.Name {
				count++
			}
		}
		if count == 0 {
			t.Fatalf("filter %s has no inline tests", e.Name)
		}
	}
	passed, failures := r.RunTests("")
	if len(failures) != 0 {
		t.Fatalf("builtin inline tests failed: %+v", failures)
	}
	if passed != len(r.Tests()) || passed < 5 {
		t.Fatalf("passed %d of %d tests", passed, len(r.Tests()))
	}
}

func TestRegistryPrecedenceAndTrust(t *testing.T) {
	home := t.TempDir()
	user := filepath.Join(home, "filters.toml")
	write(t, user, userFile)
	project := t.TempDir()
	trust := Trust{Dir: filepath.Join(home, "trust")}

	// A user filter shadows the builtin of the same name and reports it.
	r := New(Options{UserFile: user})
	e, ok := r.Lookup("make")
	if !ok || e.Source != SourceUser || e.MaxLines != 3 {
		t.Fatalf("user filter did not win: %+v", e)
	}
	if !mentions(r.Warnings(), "make") || len(r.Problems()) != 0 {
		t.Fatalf("expected one shadowing warning, got %v and %v", r.Warnings(), r.Problems())
	}
	if _, ok := r.Lookup("extra"); ok {
		t.Fatal("project filter must not load without trust")
	}

	// Within one file the first name in sorted order wins.
	if got := r.Match("dup x"); got == nil || got.Name != "aaa" {
		t.Fatalf("expected aaa, got %+v", got)
	}

	// An untrusted project file is ignored with a warning.
	write(t, filepath.Join(project, ProjectFile), projectFile)
	r = New(Options{ProjectDir: project, UserFile: user, Trust: trust})
	if _, ok := r.Lookup("extra"); ok {
		t.Fatal("untrusted project filters must be ignored")
	}
	if !mentions(r.Warnings(), "tokensaver trust") {
		t.Fatalf("expected a trust warning, got %v", r.Warnings())
	}

	// After a grant the project file wins, and the shadowed user filter reports it.
	data, err := ProjectFilters(project)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trust.Grant(project, data); err != nil {
		t.Fatal(err)
	}
	r = New(Options{ProjectDir: project, UserFile: user, Trust: trust})
	e, _ = r.Lookup("make")
	if e.Source != SourceProject || e.MaxLines != 9 {
		t.Fatalf("project filter did not win: %+v", e)
	}
	if _, ok := r.Lookup("extra"); !ok {
		t.Fatal("project filter missing after trust")
	}
	if !mentions(r.Warnings(), "shadows the user filter") {
		t.Fatalf("expected a shadowing warning, got %v", r.Warnings())
	}
	project, err = filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	list, err := trust.List()
	if err != nil || len(list) != 1 || list[0].Dir != project {
		t.Fatalf("trust list: %+v %v", list, err)
	}

	// Changing the file invalidates the grant.
	write(t, filepath.Join(project, ProjectFile), projectFile+"\n")
	if trust.Granted(project, mustRead(t, filepath.Join(project, ProjectFile))) {
		t.Fatal("a changed file must not stay trusted")
	}

	if err := trust.Revoke(project); err != nil {
		t.Fatal(err)
	}
	if err := trust.Revoke(project); err == nil {
		t.Fatal("expected an error when revoking twice")
	}
	if list, _ := trust.List(); len(list) != 0 {
		t.Fatalf("expected no grants, got %+v", list)
	}
}

func TestProjectFiltersStayInsideTheProject(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	outside := filepath.Join(t.TempDir(), "secret.toml")
	write(t, outside, userFile)
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ".tokensaver"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, ProjectFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectFilters(project); err == nil {
		t.Fatal("a filter file that escapes the project must not be read")
	}
	r := New(Options{ProjectDir: project, Trust: Trust{Dir: t.TempDir()}})
	if _, ok := r.Lookup("aaa"); ok {
		t.Fatal("escaping project filters must not load")
	}
	if len(r.Problems()) != 1 {
		t.Fatalf("expected one problem, got %v", r.Problems())
	}
}

func TestRegistrySurvivesBrokenFiles(t *testing.T) {
	home := t.TempDir()
	user := filepath.Join(home, "filters.toml")
	write(t, user, "this is not toml")
	r := New(Options{UserFile: user})
	if len(r.Problems()) != 1 || len(r.Entries()) != 22 {
		t.Fatalf("expected one problem and the builtins, got %v and %d", r.Problems(), len(r.Entries()))
	}
	// A missing user file is not a problem.
	r = New(Options{UserFile: filepath.Join(home, "absent.toml")})
	if len(r.Problems()) != 0 || len(r.Entries()) != 22 {
		t.Fatalf("unexpected outcome: %v and %d", r.Problems(), len(r.Entries()))
	}
}

func TestRunTestsReportsFailures(t *testing.T) {
	l := Load([]byte(`[filters.a]
description = "d"
match_command = "^x"
max_lines = 1

[[tests.a]]
name = "keeps one line"
input = "one\ntwo"
expected = "one"

[[tests.a]]
name = "wrong"
input = "one\ntwo"
expected = "one\ntwo"

[[tests.b]]
name = "missing filter"
input = ""
expected = ""
`), SourceUser)
	r := &Registry{index: map[string]int{}}
	r.add(l, SourceUser)
	// A test of an unknown filter is a load problem: Load never adds it, so
	// the runner cannot see it.
	passed, failures := r.RunTests("")
	if passed != 1 || len(failures) != 1 {
		t.Fatalf("passed %d with %d failures: %+v", passed, len(failures), failures)
	}
	if !mentions(r.Problems(), "filter b: filter unknown or did not load") {
		t.Fatalf("expected a problem for the unknown filter, got %v", r.Problems())
	}
	if failures[0].Filter != "a" || !strings.Contains(failures[0].Reason, "want") {
		t.Fatalf("unexpected failure: %+v", failures[0])
	}
	if p, f := r.RunTests("a"); p != 1 || len(f) != 1 {
		t.Fatalf("named run: %d passed, %d failures", p, len(f))
	}
}

func mentions(list []string, want string) bool {
	for _, s := range list {
		if strings.Contains(s, want) {
			return true
		}
	}
	return false
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
