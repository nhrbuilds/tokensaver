package server

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

func requireShellScript(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fixture executes a POSIX shebang script directly")
	}
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skipf("fixture needs /bin/sh: %v", err)
	}
}

// shimConfig puts an executable shell script called name first on PATH and
// returns a server config rooted beside it, with the built-in filters.
func shimConfig(t *testing.T, name, script string) Config {
	t.Helper()
	requireShellScript(t)
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYZE", "")
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho x >>count\n"+script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return Config{
		Root:    dir,
		Shell:   true,
		Timeout: 60 * time.Second,
		Limits:  condense.Limits{Chars: 200000, Lines: 5000},
		Filters: filters.BuiltinRegistry(),
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
}

func assertRanOnce(t *testing.T, c Config) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(c.Root, "count"))
	if err != nil || string(b) != "x\n" {
		t.Fatalf("command must run exactly once: %q %v", b, err)
	}
}

// brokenRecall returns the two ways a recall hint can be unavailable.
func brokenRecall(t *testing.T) map[string]recall.Store {
	t.Helper()
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	return map[string]recall.Store{"disabled": {}, "failing": {Dir: file}}
}

// crashLines is eslint output the analyzer cannot read; the built-in filter
// only strips its blank lines.
const crashLines = "echo 'Oops! Something went wrong'\nfor i in $(seq 1 60); do echo \"crash detail number $i\"; echo; done\n"

func TestShellOpUnreadableAnalyzerAppliesBuiltinFilter(t *testing.T) {
	for name, exit := range map[string]string{"success": "0", "failure": "2"} {
		t.Run(name, func(t *testing.T) {
			c := shimConfig(t, "eslint", crashLines+"exit "+exit+"\n")
			got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"a.js"}})
			assertRanOnce(t, c)
			if isErr != (exit != "0") {
				t.Fatalf("isError=%t for exit %s: %s", isErr, exit, got)
			}
			if strings.Contains(got, "\n\n") || !strings.Contains(got, "crash detail number 60") {
				t.Fatalf("built-in filter not applied:\n%s", got)
			}
			if !strings.Contains(got, "tokensaver recall ") {
				t.Fatalf("filtered view without hint:\n%s", got)
			}
		})
	}
}

func TestShellOpUnreadableAnalyzerFilterNeedsRecall(t *testing.T) {
	for name, store := range brokenRecall(t) {
		t.Run(name, func(t *testing.T) {
			c := shimConfig(t, "eslint", crashLines)
			c.Recall = store
			got, isErr := callShellTool(t, c, map[string]any{"command": "eslint", "args": []string{"a.js"}})
			assertRanOnce(t, c)
			if isErr || !strings.Contains(got, "number 1\n\ncrash detail number 2") {
				t.Fatalf("want the complete output, isError=%t:\n%q", isErr, got)
			}
		})
	}
}

// ruff is run with an injected output format; when it rejects the flag no
// filter may judge the error text.
func TestShellOpInjectedFlagFailureIsNotFiltered(t *testing.T) {
	c := shimConfig(t, "ruff", "echo 'error: unexpected argument'\necho\nfor i in $(seq 1 60); do echo \"usage line $i\"; done\nexit 2\n")
	got, isErr := callShellTool(t, c, map[string]any{"command": "ruff", "args": []string{"check"}})
	assertRanOnce(t, c)
	if !isErr || !strings.Contains(got, "unexpected argument\n\n") || !strings.Contains(got, "usage line 60") {
		t.Fatalf("want the raw failure, isError=%t:\n%s", isErr, got)
	}
}

func TestShellOpNoCutViewWithoutRecall(t *testing.T) {
	eslintReport := "cat <<'R'\n\n/w/big.js\n" + strings.Repeat("  1:5  error  unused  no-unused-vars\n", 70) +
		"\n✖ 70 problems (70 errors, 0 warnings)\nR\nexit 1\n"
	vitest := func(console int) string {
		return "for a in \"$@\"; do case \"$a\" in --outputFile=*) out=\"${a#--outputFile=}\";; esac; done\n" +
			"echo 'console warning'\n" + strings.Repeat("echo progress\n", console) +
			"cat >\"$out\" <<'J'\n" +
			`{"numPassedTests":1,"numFailedTests":1,"numTotalTests":2,"testResults":[{"name":"/w/calc.test.js","status":"failed","assertionResults":[{"status":"failed","fullName":"total","failureMessages":["expected 450 to be 400"]}]}]}` +
			"\nJ\nexit 1\n"
	}
	cases := []struct {
		name, cmd, script string
		args              []string
		want              []string
	}{
		{"not injected", "eslint", eslintReport, []string{"big.js"}, []string{eslintReport[len("cat <<'R'\n") : len(eslintReport)-len("R\nexit 1\n")]}},
		// The report file is gone after the call, so every finding and the
		// console text must be in the answer.
		{"report file, long console", "vitest", vitest(80), []string{"run"}, []string{"expected 450 to be 400", "console warning", "tokensaver: exit 1"}},
		{"report file, short console", "vitest", vitest(0), []string{"run"}, []string{"expected 450 to be 400", "console warning", "tokensaver: exit 1"}},
	}
	for _, tc := range cases {
		for name, store := range brokenRecall(t) {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				c := shimConfig(t, tc.cmd, tc.script)
				c.Recall = store
				got, _ := callShellTool(t, c, map[string]any{"command": tc.cmd, "args": tc.args})
				assertRanOnce(t, c)
				for _, want := range tc.want {
					if !strings.Contains(got, want) {
						t.Fatalf("missing %q:\n%s", want, got)
					}
				}
			})
		}
	}
}

func TestShellOpGoTestWithoutRecallReturnsFullOutput(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain: %v", err)
	}
	// The module cache stays where it is while HOME moves.
	c := shimConfig(t, "unused", "")
	for name, data := range map[string]string{
		"go.mod":    "module m\n\ngo 1.21\n",
		"m_test.go": "package m\n\nimport \"testing\"\n\nfunc TestPass(t *testing.T) { t.Log(\"passing detail\") }\n",
	} {
		if err := os.WriteFile(filepath.Join(c.Root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for name, store := range brokenRecall(t) {
		t.Run(name, func(t *testing.T) {
			c.Recall = store
			got, isErr := callShellTool(t, c, map[string]any{"command": "go", "args": []string{"test", "-v", "./..."}})
			if isErr || !strings.Contains(got, "=== RUN   TestPass") || !strings.Contains(got, "passing detail") || strings.Contains(got, `"Action"`) {
				t.Fatalf("want the complete text output, isError=%t:\n%s", isErr, got)
			}
		})
	}
}

// A command that succeeds while a grandchild still holds its output pipe is a
// success on every exec path.
func TestShellOpGrandchildHoldingPipeIsSuccess(t *testing.T) {
	const script = "echo done-marker\nfor i in $(seq 1 60); do echo filler; done\nsleep 3 &\n"
	userFile := filepath.Join(t.TempDir(), "filters.toml")
	if err := os.WriteFile(userFile, []byte("[filters.h]\ndescription = \"head\"\nmatch_command = \"^holder\"\nhead_lines = 1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, cmd string }{
		{"generic", "holder"},
		{"analyzed", "eslint"},
		{"filtered", "holder"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := shimConfig(t, tc.cmd, script)
			if tc.name == "filtered" {
				c.Filters = filters.New(filters.Options{UserFile: userFile, NoBuiltins: true})
			}
			got, isErr := callShellTool(t, c, map[string]any{"command": tc.cmd})
			assertRanOnce(t, c)
			if isErr || !strings.Contains(got, "done-marker") || strings.Contains(got, "WaitDelay") {
				t.Fatalf("isError=%t: %s", isErr, got)
			}
			if tc.name == "filtered" && strings.Contains(got, "filler") {
				t.Fatalf("a successful command must still be filtered: %s", got)
			}
		})
	}
}
