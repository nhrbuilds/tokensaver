package rewrite

import (
	"reflect"
	"strings"
	"testing"

	"tokensaver/internal/filters"
)

// reg is the builtin-only registry; shell built-ins such as make, git status
// and ls all decide from the generic families or builtin filters.
var reg = filters.BuiltinRegistry()

func TestCommandTable(t *testing.T) {
	// Each case feeds a command in and expects either the rewritten form or
	// an unchanged command. Rewrites never touch pipes, substitutions,
	// assignments, redirections or anything after the wrapped words.
	// A `!` negation IS rewritten: tokensaver run passes the child's exit
	// code through, so the negation still inverts exactly when the wrapped
	// command's result would.
	cases := []struct {
		name string
		in   string
		want string // "" means: no rewrite
	}{
		{"plain", "git status", Prefix + "git status"},
		{"with flags", "git status -b", Prefix + "git status -b"},
		{"second family", "ls -la", Prefix + "ls -la"},
		{"and chain", "git status && make", Prefix + "git status && " + Prefix + "make"},
		{"or chain", "make || git status", Prefix + "make || " + Prefix + "git status"},
		{"two chains", "git status && make && ls", Prefix + "git status && " + Prefix + "make && " + Prefix + "ls"},
		{"quotes kept", "make 'CFLAGS=-O2'", Prefix + "make 'CFLAGS=-O2'"},
		{"double quotes kept", `git status "--long"`, Prefix + `git status "--long"`},
		{"assignment kept", "a=1 git status", "a=1 " + Prefix + "git status"},
		{"env wrapper", "env git status", "env " + Prefix + "git status"},
		{"time wrapper", "time make", "time " + Prefix + "make"},
		{"nohup wrapper", "nohup make", "nohup " + Prefix + "make"},
		{"sudo untouched", "sudo git status", ""},
		// A redirect moves tokensaver run's own streams, so the command runs
		// as written: a file must not receive condensed output, and a
		// discarded stderr must not appear.
		{"stdout redirect untouched", "git status > f", ""},
		{"append redirect untouched", "make >> build.log 2>&1", ""},
		{"stderr redirect untouched", "git status 2>/dev/null", ""},
		{"stderr merge untouched", "make 2>&1", ""},
		{"stdin redirect kept", "make < targets.txt", Prefix + "make < targets.txt"},
		{"quoted first word", `"git" status`, Prefix + `"git" status`},
		// A substitution produces output at runtime; splicing around it would
		// claim coverage the filter cannot give.
		{"substitution arg untouched", "make $(date)", ""},
		{"substitution assignment untouched", "A=$(date) make", ""},
		{"background job untouched", "make &", ""},
		{"timeout wrapper", "timeout 30 make", "timeout 30 " + Prefix + "make"},
		{"timeout with flags", "timeout -k 1 30 make", "timeout -k 1 30 " + Prefix + "make"},
		{"command wrapper", "command make", "command " + Prefix + "make"},
		{"env flag wrapper", "env -u X make", "env -u X " + Prefix + "make"},
		{"env clearing PATH", "env -i A=1 make", ""},
		{"disabled env prefix", "TOKENSAVER_DISABLED=1 make", ""},
		{"disabled env prefix chain", "git status && TOKENSAVER_DISABLED=1 make", Prefix + "git status && TOKENSAVER_DISABLED=1 make"},
		{"pipeline untouched", "git log | grep -c x", ""},
		{"pipe stage untouched", "make | head", ""},
		{"substitution inner untouched", "echo $(git status)", ""},
		{"backtick untouched", "echo `git status`", ""},
		{"subshell untouched", "(git status)", ""},
		{"already wrapped", Prefix + "git status", ""},
		{"already wrapped in chain", "make && " + Prefix + "git status", Prefix + "make && " + Prefix + "git status"},
		{"detail flag veto", "git status --porcelain", ""},
		{"detail short flag veto", "git log -p", ""},
		{"subcommand not allowed", "npm run dev", ""},
		{"npm test allowed", "npm test", Prefix + "npm test"},
		{"interactive veto", "python script.py", ""},
		{"unknown command", "curl http://example.com", ""},
		{"parse failure", `git "status`, ""},
		{"empty", "   ", ""},
		{"comment only", "# nothing", ""},
		{"sequence not wrapped", "git status; make", Prefix + "git status; " + Prefix + "make"},
		{"multiline", "git status \\\n  -b", Prefix + "git status \\\n  -b"},
		{"utf-8 comment preserved", "make # ビルド", Prefix + "make # ビルド"},
		{"utf-8 arg preserved", "grep パターン file.txt", Prefix + "grep パターン file.txt"},
		{"emoji arg preserved", `grep "😀 pattern" file.txt`, Prefix + `grep "😀 pattern" file.txt`},
		{"heredoc parses, no rewrite", "cat <<EOF\ngit status\nEOF", ""},
		{"process substitution untouched", "diff <(git log) <(git status)", ""},
		{"declaration then family", "arr=(1 2); git status", "arr=(1 2); " + Prefix + "git status"},
		{"brace expansion kept", "make {a,b}", Prefix + "make {a,b}"},
		{"negation keeps semantics", "! git status", "! " + Prefix + "git status"},
		// An analyzer can reduce a command the filter policy vetoes, such as
		// "python -m pytest" whose first word is a REPL.
		{"pytest via python wrapped", "python3 -m pytest -v", Prefix + "python3 -m pytest -v"},
		{"pytest direct wrapped", "pytest", Prefix + "pytest"},
		{"rspec wrapped", "rspec", Prefix + "rspec"},
		{"vitest run wrapped", "vitest run", Prefix + "vitest run"},
		// The go tool's build and vet diagnostics are structured, so they
		// are worth reducing too.
		{"go build wrapped", "go build ./...", Prefix + "go build ./..."},
		{"go vet wrapped", "go vet ./...", Prefix + "go vet ./..."},
		// A plain python invocation is still an interactive veto.
		{"plain python still vetoed", "python3 script.py", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := Command(reg, tc.in)
			if tc.want == "" {
				if ok {
					t.Fatalf("expected no rewrite, got %q", got)
				}
				return
			}
			if !ok {
				t.Fatalf("expected a rewrite, got none")
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnchangedBytesOutsideSplice(t *testing.T) {
	// Everything before the wrapped words and after the last argument must be
	// byte identical, including quoting and whitespace inside the splice.
	cases := []string{
		"a=1 b=2  git status   # trailing comment",
		"env VAR=x make target1 target2",
		"git -C /tmp status --branch",
		"\tmake\ttargets",
	}
	for _, in := range cases {
		got, ok := Command(reg, in)
		if !ok {
			t.Fatalf("%q: expected a rewrite", in)
		}
		if !strings.Contains(got, "tokensaver run ") {
			t.Fatalf("%q: missing prefix in %q", in, got)
		}
		// Stripping the inserted prefixes must give back the input.
		stripped := strings.ReplaceAll(got, "tokensaver run ", "")
		if stripped != in {
			t.Fatalf("rewriting is not a pure splice:\n in  %q\n out %q", in, stripped)
		}
	}
}

func TestParseFailureMeansNoRewrite(t *testing.T) {
	for _, in := range []string{"git status &&", "make 'x", "git status >", "if true"} {
		if got, ok := Command(reg, in); ok {
			t.Fatalf("%q: expected no rewrite, got %q", in, got)
		}
	}
}

func TestPrefix(t *testing.T) {
	if Prefix != "tokensaver run " {
		t.Fatalf("Prefix = %q", Prefix)
	}
}

func TestEffectiveAlignment(t *testing.T) {
	// The splice must start at the first effective word, not at the first
	// word of the statement, when wrappers or assignments precede it.
	got, ok := Command(reg, "a=1 env time git status")
	if !ok {
		t.Fatal("expected a rewrite")
	}
	if !reflect.ValueOf(got).IsValid() || !strings.Contains(got, "tokensaver run git status") {
		t.Fatalf("got %q", got)
	}
}
