package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanMake(t *testing.T) {
	for _, argv := range [][]string{{"make"}, {"make", "-k"}, {"make", "-j4"}, {"gmake"}} {
		p, ok := Analyze(argv)
		if !ok || p.Name != "make" {
			t.Fatalf("%v: got ok=%v name=%q", argv, ok, p.Name)
		}
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v: argv was rewritten: %q", argv, p.Argv)
		}
	}
	// cmake is claimed by its own builder analyzer, never by make's.
	if p, ok := Analyze([]string{"cmake", "--build", "."}); !ok || p.Name != "cmake" {
		t.Fatalf("cmake --build should be the cmake analyzer: %v %q", ok, p.Name)
	}
}

func TestReduceMakeKeepsEveryError(t *testing.T) {
	// 40 failed compiles with the same message, each followed by its fatal
	// line. Every error and every fatal line must survive.
	var b strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "gcc -c src/f%02d.c -o f%02d.o\n", i, i)
		fmt.Fprintf(&b, "src/f%02d.c: In function 'f%d':\n", i, i)
		fmt.Fprintf(&b, "src/f%02d.c:1:23: error: initialization of 'int' from 'char *' makes integer from pointer without a cast\n", i)
		fmt.Fprintf(&b, "    1 | int f%d(void){ int v = \"s\"; }\n", i)
		fmt.Fprintf(&b, "      |                       ^~~~\n")
		fmt.Fprintf(&b, "make: *** [Makefile:4: f%02d.o] Error 1\n", i)
	}
	res := ReduceForTest("make", []byte(b.String()))
	// Each error is in a different file, so each is a distinct diagnostic and
	// none is folded away: all 40 must appear with their location.
	for _, needle := range []string{"src/f00.c:1:23", "src/f19.c:1:23", "src/f39.c:1:23"} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("diagnostic location lost (%s):\n%s", needle, res.Text)
		}
	}
	if n := strings.Count(res.Text, "error: initialization"); n != 40 {
		t.Fatalf("expected 40 errors, got %d:\n%s", n, res.Text)
	}
	// All 40 fatal lines survive, so every failed target is named.
	if n := strings.Count(res.Text, "make: ***"); n != 40 {
		t.Fatalf("expected 40 fatal lines, got %d:\n%s", n, res.Text)
	}
	// Recipe echoes and caret art are gone.
	if strings.Contains(res.Text, "gcc -c src/f00.c") || strings.Contains(res.Text, "^~~~") {
		t.Fatalf("noise kept:\n%s", res.Text)
	}
}

func TestReduceMakeFoldsSameFileRepeat(t *testing.T) {
	// The same message repeated within one file folds to a range.
	var b strings.Builder
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "src/one.c:%d:5: error: unused variable 'x'\n", i+1)
	}
	res := ReduceForTest("make", []byte(b.String()))
	if !strings.Contains(res.Text, "src/one.c:1-30") || !strings.Contains(res.Text, "(×30)") {
		t.Fatalf("same-file repeats not folded:\n%s", res.Text)
	}
}

func TestReduceMakeKeepsScriptOutput(t *testing.T) {
	// A recipe whose command is a script, not a compiler: its output is the
	// result and must be kept. A fatal line is kept too.
	raw := "make[1]: Entering directory '/x'\n" +
		"python3 -m pytest -q\n" +
		"1 failed, 2 passed\n" +
		"make[1]: Leaving directory '/x'\n" +
		"make: *** [Makefile:9: test] Error 1\n"
	res := ReduceForTest("make", []byte(raw))
	if !strings.Contains(res.Text, "1 failed, 2 passed") {
		t.Fatalf("script output dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "make: *** [Makefile:9: test] Error 1") {
		t.Fatalf("fatal line dropped:\n%s", res.Text)
	}
	if strings.Contains(res.Text, "Entering directory") {
		t.Fatalf("directory noise kept:\n%s", res.Text)
	}
}

func TestReduceMakeRejectsNonMake(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "ok  \tp\t0.1s\n"} {
		if r := ReduceForTest("make", []byte(in)); r.Text != "" {
			t.Fatalf("non-make output claimed: %q", r.Text)
		}
	}
}

func TestReduceMakeOnEmpty(t *testing.T) {
	// "make: nothing to be done" style output has no diagnostics; the analyzer
	// declines so the filter's on_empty message still applies.
	if r := ReduceForTest("make", []byte("make: Nothing to be done for 'all'.\n")); r.Text != "" {
		t.Fatalf("clean make claimed: %q", r.Text)
	}
}
