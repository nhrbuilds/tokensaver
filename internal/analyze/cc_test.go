package analyze

import (
	"fmt"
	"strings"
	"testing"
)

func TestPlanCC(t *testing.T) {
	// The compiler analyzers parse the command's own text: no flag is injected,
	// so the argv comes through unchanged and the console output stays the
	// recall source.
	for _, argv := range [][]string{
		{"gcc", "-c", "main.c"},
		{"g++", "-c", "main.cc"},
		{"cc", "main.c"},
		{"clang", "-c", "main.c"},
		{"clang++", "-c", "main.cc"},
	} {
		p, ok := Analyze(argv)
		if !ok || p.Name != "cc" {
			t.Fatalf("%v: got ok=%v name=%q", argv, ok, p.Name)
		}
		if strings.Join(p.Argv, " ") != strings.Join(argv, " ") {
			t.Fatalf("%v: argv was rewritten: %q", argv, strings.Join(p.Argv, " "))
		}
	}
	// Another command is never claimed by the cc analyzer. "go build" is
	// claimed, but by the go analyzer, which reads the go tool's own shape.
	if p, ok := Analyze([]string{"go", "build"}); ok {
		if p.Name == "cc" {
			t.Fatal("go build was claimed by the cc analyzer")
		}
		if p.Name != "go-build" {
			t.Fatalf("go build claimed by %q", p.Name)
		}
	}
	if _, ok := Analyze([]string{"rustc", "main.rs"}); ok {
		t.Fatal("rustc was claimed by the cc analyzer")
	}
}

func TestReduceCCFloodCollapsesRepeats(t *testing.T) {
	// 120 identical errors on consecutive lines, each with a source echo and
	// caret art. The analyzer must keep all 120 in one line naming the range.
	var b strings.Builder
	b.WriteString("flood.c: In function 'main':\n")
	for i := 0; i < 120; i++ {
		line := 2 + i
		fmt.Fprintf(&b, "flood.c:%d:12: error: initialization of 'int' from 'char *' makes integer from pointer without a cast [-Wint-conversion]\n", line)
		fmt.Fprintf(&b, "  %d |   int v%d = \"s\";\n", line, i)
		b.WriteString("      |            ^~~~\n")
	}
	res := ReduceForTest("cc", []byte(b.String()))
	// Every error keeps its own source line, so the flood is written as one
	// repeat block that expands back to all 120.
	for _, needle := range []string{"In function 'main'", "[repeat 120 × 3 lines", "flood.c:⟨2..121⟩:12: error:", `int v⟨0..119⟩ = "s";`} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("flood lost %q:\n%s", needle, res.Text)
		}
	}
	if len(res.Text) > b.Len()/10 {
		t.Fatalf("flood not collapsed:\n%s", res.Text)
	}
}

func TestReduceCCKeepsDistinctDiagnosticsAndNotes(t *testing.T) {
	raw := `main.c: In function 'main':
main.c:6:12: error: assignment to 'int' from 'char *' makes integer from pointer without a cast
    6 |     c.mode = "x";
      |            ^
main.c:7:5: error: too many arguments to function 'compute'; expected 2, have 3
    7 |     compute(1, 2, 3);
      |     ^~~~~~~       ~
base.h:2:5: note: declared here
    2 | int compute(int a, int b);
      |     ^~~~~~~
main.c:9:13: warning: unused variable 'tmp' [-Wunused-variable]
    9 |     int tmp;
      |         ^~~
main.c:10:13: warning: unused variable 'tmp' [-Wunused-variable]
   10 |     int tmp;
      |         ^~~
`
	res := ReduceForTest("cc", []byte(raw))
	for _, needle := range []string{
		"main.c:6:12: error: assignment to 'int'",
		"main.c:7:5: error: too many arguments",
		"base.h:2:5: note: declared here",
		"warning: unused variable 'tmp'",
		"main.c:9-10",
		"(×2)",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("cc summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceCCKeepsLinkerError(t *testing.T) {
	// Link an object that calls an undefined dispatch_invoice function.
	// A linker failure has no ordinary compiler file/line/column tuple.
	raw := "/usr/bin/ld: invoices.o: in function `main':\n" +
		"invoices.c:(.text+0xa): undefined reference to `dispatch_invoice'\n" +
		"collect2: error: ld returned 1 exit status\n"
	got := ReduceForTest("cc", []byte(raw))
	for _, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		if !strings.Contains(got.Text, line) {
			t.Fatalf("missing %q in %q", line, got.Text)
		}
	}
}

func TestReduceCCRejectsNonCompilerOutput(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "ok  \tp\t0.1s\n"} {
		if r := ReduceForTest("cc", []byte(in)); r.Text != "" {
			t.Fatalf("non-compiler output claimed: %q", r.Text)
		}
	}
}

func TestReduceCCClangStyleDiagnostics(t *testing.T) {
	// clang uses single quotes and adds a trailing "N warning generated." line.
	raw := "main.c:1:21: warning: unused variable 'x' [-Wunused-variable]\n" +
		"    1 | int main(void){ int x; return 0; }\n" +
		"      |                     ^\n" +
		"1 warning generated.\n"
	res := ReduceForTest("cc", []byte(raw))
	if !strings.Contains(res.Text, "warning: unused variable 'x'") {
		t.Fatalf("clang diagnostic dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "1 warning generated.") {
		t.Fatalf("clang summary line dropped:\n%s", res.Text)
	}
}

func TestReduceCCMultilineGate(t *testing.T) {
	// One warning is enough to claim the output as compiler diagnostics, even
	// though the whole text has several lines.
	res := ReduceForTest("cc", []byte("a.c:1:1: warning: hello\n"))
	if res.Text == "" {
		t.Fatal("a single warning line must be recognized")
	}
}
