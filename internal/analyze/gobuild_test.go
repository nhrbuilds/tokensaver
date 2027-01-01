package analyze

import (
	"strconv"
	"strings"
	"testing"
)

func TestPlanGoBuild(t *testing.T) {
	for _, argv := range [][]string{
		{"go", "build"},
		{"go", "build", "./..."},
		{"go", "vet", "./..."},
	} {
		p, ok := Analyze(argv)
		if !ok {
			t.Fatalf("%v was not claimed", argv)
		}
		if p.Name != "go-build" && p.Name != "go-vet" {
			t.Fatalf("%v claimed by %q", argv, p.Name)
		}
		// No flag is injected: the go command has no machine-readable build
		// form, so the console output stays the parsed and recalled text.
		if len(p.Argv) != len(argv) {
			t.Fatalf("%v was rewritten to %v", argv, p.Argv)
		}
	}
}

// "go test" belongs to the go test analyzer, which reads the event stream.
func TestPlanGoBuildLeavesGoTest(t *testing.T) {
	p, ok := Analyze([]string{"go", "test", "-v", "./..."})
	if !ok || p.Name != "go-test" {
		t.Fatalf("go test claimed by %q (ok=%v)", p.Name, ok)
	}
}

// foldableTail is appended to inputs that would otherwise save nothing, which
// the reducer refuses.
const foldableTail = "z.go:1:1: undefined: w\nz.go:2:1: undefined: w\nz.go:3:1: undefined: w\n"

// A multi-line build log must be recognised: a whole-text anchor would match
// only a single line and silently return nothing.
func TestReduceGoBuildKeepsEveryDiagnostic(t *testing.T) {
	raw := "# example.com/pkg\n" +
		"a/f0.go:4:14: cannot use \"not an int\" (untyped string constant) as int value in variable declaration\n" +
		"a/f1.go:4:14: cannot use \"not an int\" (untyped string constant) as int value in variable declaration\n" +
		"b/f0.go:9:2: undefined: missing\n" +
		"a/f17.go:4:14: too many errors\n"
	res := ReduceForTest("go-build", []byte(raw+foldableTail))
	if res.Text == "" {
		t.Fatal("a multi-line build log was not recognized")
	}
	for _, want := range []string{
		"a/f0.go:4:14: cannot use",
		"a/f1.go:4:14: cannot use",
		"b/f0.go:9:2: undefined: missing",
		"a/f17.go:4:14: too many errors",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("diagnostic dropped: %q\n%s", want, res.Text)
		}
	}
	// The header says which package failed, so it stays above its diagnostics.
	if !strings.HasPrefix(res.Text, "# example.com/pkg\n") {
		t.Fatalf("the package header was dropped:\n%s", res.Text)
	}
}

// The go tool prints no severity word, so the reduction must not invent one:
// adding "error:" would make the result larger than the raw output.
func TestReduceGoBuildKeepsTheToolsOwnShape(t *testing.T) {
	raw := "a/f0.go:4:14: cannot use \"not an int\" as int value\n"
	res := ReduceForTest("go-build", []byte(raw+foldableTail))
	if strings.Contains(res.Text, "error:") {
		t.Fatalf("a severity word was invented:\n%s", res.Text)
	}
	if !strings.HasPrefix(strings.TrimSpace(res.Text), "a/f0.go:4:14:") {
		t.Fatalf("the location was not preserved:\n%s", res.Text)
	}
}

// A diagnostic repeated in one file folds into one line naming the range and
// the count, so a flood of one error costs one line.
func TestReduceGoBuildFoldsRepeats(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		b.WriteString("f.go:")
		b.WriteString(strconv.Itoa(i*5 + 4))
		b.WriteString(":14: cannot use \"not an int\" as int value\n")
	}
	res := ReduceForTest("go-build", []byte(b.String()))
	if !strings.Contains(res.Text, "f.go:4-149") {
		t.Fatalf("the folded range is wrong:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "(×30)") {
		t.Fatalf("the count is missing:\n%s", res.Text)
	}
}

// The same error in two different files stays two lines: the file is part of
// the diagnostic's identity, and folding across files would lose the
// locations.
func TestReduceGoBuildKeepsTheSameErrorInTwoFiles(t *testing.T) {
	raw := "a/f.go:4:14: cannot use \"not an int\" as int value\n" +
		"b/f.go:4:14: cannot use \"not an int\" as int value\n"
	res := ReduceForTest("go-build", []byte(raw+foldableTail))
	if strings.Contains(res.Text, "×2") {
		t.Fatalf("two files were folded into one:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "a/f.go:4:14") || !strings.Contains(res.Text, "b/f.go:4:14") {
		t.Fatalf("a file was lost:\n%s", res.Text)
	}
}

// vet re-reports a compiler error with a "vet: " prefix and prints its own
// findings without one. Both are diagnostics and both are kept.
func TestReduceGoVetKeepsBothShapes(t *testing.T) {
	raw := "# example.com/pkg\n" +
		"vet: a/f0.go:4:14: cannot use \"not an int\" as int value\n" +
		"v.go:6:14: fmt.Printf format %d has arg \"string\" of wrong type string\n"
	res := ReduceForTest("go-vet", []byte(raw))
	if res.Text == "" {
		t.Fatal("vet output was not recognized")
	}
	for _, want := range []string{
		"a/f0.go:4:14: cannot use",
		"v.go:6:14: fmt.Printf format %d has arg",
	} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("diagnostic dropped: %q\n%s", want, res.Text)
		}
	}
}

// A file path may contain a colon, so the location is read from the
// ":line:col:" delimiter rather than stopped at the first colon.
func TestReduceGoBuildKeepsAColonicPath(t *testing.T) {
	raw := "my:dir/f.go:4:14: cannot use \"not an int\" as int value\n"
	res := ReduceForTest("go-build", []byte(raw+foldableTail))
	if !strings.Contains(res.Text, "my:dir/f.go:4:14") {
		t.Fatalf("the path was truncated:\n%s", res.Text)
	}
}

func TestReduceGoBuildRejectsForeign(t *testing.T) {
	for _, in := range []string{
		"",
		"hello world\n",
		"go: downloading example.com/pkg v1.2.3\n",
	} {
		if r := ReduceForTest("go-build", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}
