package analyze

import (
	"fmt"
	"strings"
	"testing"
)

const swiftOut = `Building for debugging...
[0/5] Write sources
[1/5] Write swift-version--1664250CEEB618A4.txt
[3/7] Emitting module App
[4/7] Compiling App main.swift
/tmp/App/Sources/App/main.swift:5:12: error: cannot convert return expression of type 'String' to return type 'Int'
 3 | 
 4 | func broken() -> Int {
 5 |     return "not an int"
   |            ` + "`" + `- error: cannot convert return expression of type 'String' to return type 'Int'
 6 | }
 7 | 

/tmp/App/Sources/App/main.swift:9:18: warning: initialization of variable 'x' was never used; consider replacing with assignment to '_' or removing it
 8 | 
 9 |     var x = 1
   |         ` + "`" + `- warning: initialization of variable 'x' was never used; consider replacing with assignment to '_' or removing it
10 | }
`

func TestReduceSwiftKeepsEveryDiagnostic(t *testing.T) {
	res := ReduceForTest("swift", []byte(swiftOut))
	for _, needle := range []string{
		"/tmp/App/Sources/App/main.swift:5:12: error: cannot convert return expression of type 'String' to return type 'Int'",
		"/tmp/App/Sources/App/main.swift:9:18: warning: initialization of variable 'x' was never used",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("swift summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The source stays; the progress lines and the caret art are dropped.
	if !strings.Contains(res.Text, `5 |     return "not an int"`) {
		t.Fatalf("source excerpt lost:\n%s", res.Text)
	}
	for _, noise := range []string{"[4/7] Compiling", "Building for debugging", "`- "} {
		if strings.Contains(res.Text, noise) {
			t.Fatalf("swift noise kept (%q):\n%s", noise, res.Text)
		}
	}
}

func TestReduceSwiftFoldsFlood(t *testing.T) {
	var b strings.Builder
	b.WriteString("Building for debugging...\n[4/7] Compiling Big main.swift\n")
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&b, "/tmp/Big/Sources/Big/main.swift:%d:12: error: cannot convert return expression of type 'String' to return type 'Int'\n", i*4+4)
		fmt.Fprintf(&b, " %d |     return \"not an int %d\"\n", i*4+4, i)
		b.WriteString("   |            `- error: cannot convert return expression\n")
	}
	res := ReduceForTest("swift", []byte(b.String()))
	if !strings.Contains(res.Text, "error: cannot convert return expression of type 'String' to return type 'Int'") {
		t.Fatalf("swift fold lost the message:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "(×80)") {
		t.Fatalf("swift flood not folded:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "main.swift:4-320") {
		t.Fatalf("the folded range must span every error:\n%s", res.Text)
	}
}

// The note swift prints inside the caret art under an error carries the fix
// ("add missing case"). Dropping the caret art must not drop that note.
func TestReduceSwiftKeepsTheInlineNote(t *testing.T) {
	raw := "Building for debugging...\n[4/7] Compiling App main.swift\n" +
		"/tmp/App/Sources/App/main.swift:7:5: error: switch must be exhaustive\n" +
		" 5 | \n 6 | func pick(_ c: Color) -> Int {\n 7 |     switch c {\n" +
		"   |     |- error: switch must be exhaustive\n" +
		"   |     `- note: add missing case: '.blue'\n" +
		" 8 |     case .red:\n 9 |         return 1\n"
	res := ReduceForTest("swift", []byte(raw))
	if !strings.Contains(res.Text, "add missing case: '.blue'") {
		t.Fatalf("the inline note was dropped:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "error: switch must be exhaustive") {
		t.Fatalf("the error was dropped:\n%s", res.Text)
	}
	// The caret art around the note is still gone.
	if strings.Contains(res.Text, "`- note") || strings.Contains(res.Text, "|- error") {
		t.Fatalf("caret art kept:\n%s", res.Text)
	}
}

// A repeated diagnostic keeps its note once, not once per repetition.
func TestReduceSwiftFoldsRepeatedNotes(t *testing.T) {
	var b strings.Builder
	b.WriteString("Building for debugging...\n")
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&b, "/tmp/App/Sources/App/main.swift:%d:5: error: switch must be exhaustive\n", i*7+7)
		fmt.Fprintf(&b, " %d |     switch c {\n", i*7+7)
		b.WriteString("   |     |- error: switch must be exhaustive\n")
		b.WriteString("   |     `- note: add missing case: '.blue'\n")
	}
	res := ReduceForTest("swift", []byte(b.String()))
	if n := strings.Count(res.Text, "add missing case"); n != 1 {
		t.Fatalf("want the note once, got %d:\n%s", n, res.Text)
	}
	if !strings.Contains(res.Text, "(×40)") {
		t.Fatalf("the diagnostic should fold with a count:\n%s", res.Text)
	}
}

func TestReduceSwiftRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "Building for debugging...\n"} {
		if r := ReduceForTest("swift", []byte(in)); r.Text != "" {
			t.Fatalf("foreign swift input claimed: %q", r.Text)
		}
	}
}

func TestPlanSwift(t *testing.T) {
	if p, ok := Analyze([]string{"swift", "build"}); !ok || p.Name != "swift" {
		t.Fatalf("swift build plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"swift", "build", "-c", "release"}); !ok || p.Name != "swift" {
		t.Fatalf("swift build -c release plan: %v %q", ok, p.Name)
	}
	if strings.Join(mustPlan(t, []string{"swift", "build"}).Argv, " ") != "swift build" {
		t.Fatal("swift argv was rewritten")
	}
	// Only the build subcommand is claimed.
	for _, a := range [][]string{{"swift", "run"}, {"swift", "test"}, {"swift", "package", "init"}} {
		if _, ok := Analyze(a); ok {
			t.Fatalf("%v must not be claimed", a)
		}
	}
}
