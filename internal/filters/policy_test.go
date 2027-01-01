package filters

import (
	"runtime"
	"strings"
	"testing"
)

func TestDecide(t *testing.T) {
	r := BuiltinRegistry()
	cases := []struct {
		argv   []string
		wrap   bool
		filter string
		reason string
	}{
		{argv: []string{"git", "status"}, wrap: true},
		{argv: []string{"git", "log"}, wrap: true},
		{argv: []string{"go", "test", "-v", "-fuzz", "FuzzX"}, reason: "detail flag"},
		{argv: []string{"go", "test", "-v", "--fuzz=FuzzX"}, reason: "detail flag"},
		{argv: []string{"go", "test", "-v", "-test.fuzz=FuzzX"}, reason: "detail flag"},
		{argv: []string{"go", "test", "-v", "--test.fuzz", "FuzzX"}, reason: "detail flag"},
		{argv: []string{"git", "log", "-p"}, reason: "detail flag"},
		{argv: []string{"git", "log", "-np"}, reason: "detail flag"},
		{argv: []string{"git", "log", "--patch=1"}, reason: "detail flag"},
		{argv: []string{"git", "status", "--porcelain"}, reason: "detail flag"},
		{argv: []string{"git", "status", "-sb"}, reason: "detail flag"},
		{argv: []string{"git", "commit", "-m", "status"}, reason: "subcommand"},
		{argv: []string{"git", "diff"}, wrap: true},
		{argv: []string{"git", "show"}, wrap: true},
		{argv: []string{"git", "push"}, reason: "subcommand"},
		{argv: []string{"git", "-C", "/repo", "status"}, wrap: true},
		{argv: []string{"git"}, reason: "subcommand"},
		{argv: []string{"kubectl", "-n", "ns", "get", "pods"}, wrap: true},
		{argv: []string{"kubectl", "get", "pods", "-o", "json"}, reason: "detail flag"},
		{argv: []string{"kubectl", "get", "pods", "--output=yaml"}, reason: "detail flag"},
		{argv: []string{"kubectl", "logs", "-f", "pod"}, reason: "detail flag"},
		{argv: []string{"kubectl", "exec", "-it", "pod", "sh"}, reason: "subcommand"},
		{argv: []string{"ls"}, wrap: true},
		{argv: []string{"/usr/bin/ls", "-l"}, wrap: true},
		{argv: []string{"make"}, wrap: true, filter: "make"},
		{argv: []string{"make", "-j4", "all"}, wrap: true, filter: "make"},
		{argv: []string{"df", "-h"}, wrap: true, filter: "df"},
		{argv: []string{"ps", "aux"}, wrap: true, filter: "ps"},
		{argv: []string{"terraform", "plan", "-out=x"}, wrap: true, filter: "terraform-plan"},
		{argv: []string{"terraform", "apply"}, reason: "no filter"},
		{argv: []string{"shellcheck", "x.sh"}, wrap: true, filter: "shellcheck"},
		// tsc, eslint and ruff filters must not capture structured output
		// formats: those fall through to the generic condenser.
		{argv: []string{"eslint", "src/"}, wrap: true, filter: "eslint"},
		{argv: []string{"eslint", "-f", "json", "src/"}, wrap: true},
		{argv: []string{"eslint", "--format", "json", "src/"}, wrap: true},
		{argv: []string{"ruff", "check", "."}, wrap: true, filter: "ruff"},
		{argv: []string{"ruff", "--format", "json", "check"}, wrap: true},
		{argv: []string{"ruff", "--statistics", "check"}, wrap: true},
		{argv: []string{"tsc", "--noEmit"}, wrap: true, filter: "tsc"},
		{argv: []string{"tsc", "--showConfig"}, wrap: true},
		{argv: []string{"npm", "install"}, wrap: true},
		{argv: []string{"npm", "run", "dev"}, reason: "subcommand"},
		{argv: []string{"go", "test", "./..."}, wrap: true},
		{argv: []string{"go", "-C", "dir", "test"}, wrap: true},
		{argv: []string{"go", "run", "main.go"}, reason: "subcommand"},
		{argv: []string{"docker", "build", "."}, wrap: true},
		{argv: []string{"docker", "logs", "-f", "web"}, reason: "detail flag"},
		{argv: []string{"grep", "-rn", "x", "."}, wrap: true},
		{argv: []string{"grep", "-c", "x", "f"}, reason: "detail flag"},
		{argv: []string{"cat", "file"}, reason: "no filter"},
		{argv: []string{"head", "-5", "file"}, reason: "no filter"},
		{argv: []string{"curl", "https://example.com"}, reason: "no filter"},
		{argv: []string{"vim", "file"}, reason: "interactive"},
		{argv: []string{"python3"}, reason: "interactive"},
		{argv: []string{"tokensaver", "run", "ls"}, reason: "already wrapped"},
		{argv: []string{"sudo", "ls"}, reason: "no filter"},
		{argv: nil, reason: "no command"},
	}
	for _, c := range cases {
		d := r.Decide(c.argv)
		if d.Wrap != c.wrap {
			t.Errorf("%v: wrap=%t, want %t (%s)", c.argv, d.Wrap, c.wrap, d.Reason)
		}
		name := ""
		if d.Filter != nil {
			name = d.Filter.Name
		}
		if name != c.filter {
			t.Errorf("%v: filter=%q, want %q", c.argv, name, c.filter)
		}
		if c.reason != "" && !strings.Contains(d.Reason, c.reason) {
			t.Errorf("%v: reason=%q, want it to mention %q", c.argv, d.Reason, c.reason)
		}
		if d.Wrap && d.Filter == nil && !d.Generic {
			t.Errorf("%v: a wrapped command needs a filter or the generic condenser", c.argv)
		}
	}
}

// Windows executable names lose their .exe suffix like any other extension.
// The check stays Windows-only because filepath.Base uses OS separators.
func TestDecideWindowsExecutable(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("backslash separators exist only on Windows")
	}
	r := BuiltinRegistry()
	if d := r.Decide([]string{`C:\bin\git.exe`, "status"}); !d.Wrap {
		t.Errorf("C:\\bin\\git.exe status: wrap=false, want true (%s)", d.Reason)
	}
}

func TestEffective(t *testing.T) {
	cases := []struct {
		words []string
		argv  []string
		first int
	}{
		{[]string{"ls"}, []string{"ls"}, 0},
		{[]string{"FOO=1", "git", "status"}, []string{"git", "status"}, 1},
		// sudo is deliberately not a wrapper: it may not resolve tokensaver
		// on its own PATH and would run the filter as root.
		{[]string{"sudo", "git", "status"}, []string{"sudo", "git", "status"}, 0},
		{[]string{"env", "FOO=1", "git", "status"}, []string{"git", "status"}, 2},
		{[]string{"time", "make"}, []string{"make"}, 1},
		{[]string{"nohup", "npm", "test"}, []string{"npm", "test"}, 1},
		{[]string{"env"}, []string{}, 1},
		{[]string{"1bad=1", "ls"}, []string{"1bad=1", "ls"}, 0},
	}
	for _, c := range cases {
		argv, first := Effective(c.words)
		if first != c.first || strings.Join(argv, " ") != strings.Join(c.argv, " ") {
			t.Errorf("%v: got %v at %d, want %v at %d", c.words, argv, first, c.argv, c.first)
		}
	}
}

func TestHasDetail(t *testing.T) {
	if !hasDetail([]string{"-np"}, []string{"-p"}) || !hasDetail([]string{"--patch=1"}, []string{"--patch"}) {
		t.Fatal("expected detail flags")
	}
	if hasDetail([]string{"--patchwork"}, []string{"--patch"}) || hasDetail([]string{"-x"}, []string{"-p"}) || hasDetail([]string{"p"}, []string{"-p"}) {
		t.Fatal("unexpected detail flag")
	}
}

func TestIncompleteWrapper(t *testing.T) {
	for _, argv := range [][]string{{"env", "-u"}, {"timeout", "-k"}, {"env", "-C"}} {
		words, n := Effective(argv)
		if len(words) != 0 || n != len(argv) {
			t.Fatalf("%v: %v %d", argv, words, n)
		}
	}
}
