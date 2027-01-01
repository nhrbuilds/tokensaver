package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// ── flake8 ────────────────────────────────────────────────────────────────

func TestReduceFlake8KeepsEveryIssue(t *testing.T) {
	raw := "app.py:1:1: F401 'os' imported but unused\n" +
		"app.py:2:1: F401 'sys' imported but unused\n" +
		"app.py:7:6: E225 missing whitespace around operator\n"
	res := ReduceForTest("flake8", []byte(raw))
	for _, needle := range []string{
		"app.py:1:1: error F401: 'os' imported but unused",
		"app.py:2:1: error F401: 'sys' imported but unused",
		"app.py:7:6: error E225: missing whitespace around operator",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("flake8 summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceFlake8FoldsRepeats(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "big.py:%d:7: E225 missing whitespace around operator\n", i*3+4)
	}
	res := ReduceForTest("flake8", []byte(b.String()))
	if !strings.Contains(res.Text, "error E225: missing whitespace around operator") ||
		!strings.Contains(res.Text, "(×150)") {
		t.Fatalf("flake8 repeats not folded:\n%s", res.Text)
	}
}

func TestReduceFlake8RejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", "app.py:1:1 something\n"} {
		if r := ReduceForTest("flake8", []byte(in)); r.Text != "" {
			t.Fatalf("foreign flake8 input claimed: %q", r.Text)
		}
	}
}

func TestPlanFlake8(t *testing.T) {
	if p, ok := Analyze([]string{"flake8", "app.py"}); !ok || p.Name != "flake8" {
		t.Fatalf("flake8 plan: %v %q", ok, p.Name)
	}
}

// ── pylint ────────────────────────────────────────────────────────────────

const pylintOut = `************* Module app
app.py:1:0: C0114: Missing module docstring (missing-module-docstring)
app.py:6:4: W0612: Unused variable 'unused' (unused-variable)
app.py:7:4: W0612: Unused variable 'y' (unused-variable)

----------------------------------------------------------------------
Your code has been rated at 0.00/10 (previous run: 0.00/10, +0.00)
`

func TestReducePylintKeepsEveryIssue(t *testing.T) {
	res := ReduceForTest("pylint", []byte(pylintOut))
	for _, needle := range []string{
		"app.py:1: error C0114: Missing module docstring",
		"app.py:6:4: error W0612: Unused variable 'unused'",
		"app.py:7:4: error W0612: Unused variable 'y'",
		"Your code has been rated at 0.00/10",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("pylint summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReducePylintJSONKeepsEveryIssue(t *testing.T) {
	raw := `[{"type":"convention","module":"app","line":1,"column":0,"path":"app.py",
	"symbol":"missing-module-docstring","message":"Missing module docstring","message-id":"C0114"}]`
	res := ReduceForTest("pylint-json", []byte(raw))
	if !strings.Contains(res.Text, "app.py:1:0: C0114: Missing module docstring (missing-module-docstring)") {
		t.Fatalf("pylint json summary wrong:\n%s", res.Text)
	}
}

func TestReducePylintRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", `[{"foo":1}]`} {
		if r := ReduceForTest("pylint", []byte(in)); r.Text != "" {
			t.Fatalf("foreign pylint input claimed: %q", r.Text)
		}
	}
}

func TestPlanPylint(t *testing.T) {
	if p, ok := Analyze([]string{"pylint", "app.py"}); !ok || p.Name != "pylint" {
		t.Fatalf("pylint plan: %v %q", ok, p.Name)
	}
	// A user-chosen JSON format is honored and routed to the JSON reducer.
	if p, ok := Analyze([]string{"pylint", "--output-format", "json", "app.py"}); !ok || p.Name != "pylint" {
		t.Fatalf("pylint json plan: %v %q", ok, p.Name)
	}
}

// ── rubocop ───────────────────────────────────────────────────────────────

const rubocopOut = `Inspecting 1 file
W

Offenses:

f.rb:1:1: C: [Correctable] Style/FrozenStringLiteralComment: Missing frozen string literal comment.
def bad_method(x)
^
f.rb:5:3: W: [Correctable] Lint/UselessAssignment: Useless assignment to variable - unused.
  unused = 5
  ^^^^^^
f.rb:8:1: C: Style/Documentation: Missing top-level documentation comment for class Foo.
class Foo
^^^^^^^^^

1 file inspected, 3 offenses detected, 2 offenses autocorrectable
`

func TestReduceRubocopKeepsEveryOffense(t *testing.T) {
	res := ReduceForTest("rubocop", []byte(rubocopOut))
	for _, needle := range []string{
		"f.rb:1:1: convention Style/FrozenStringLiteralComment: Missing frozen string literal comment.",
		"f.rb:5:3: warning Lint/UselessAssignment: Useless assignment to variable - unused.",
		"f.rb:8:1: convention Style/Documentation: Missing top-level documentation comment for class Foo.",
		"1 file inspected, 3 offenses detected",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("rubocop summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// The echoed source stays and the caret art is dropped.
	if !strings.Contains(res.Text, "def bad_method(x)") || strings.Contains(res.Text, "^^^^^") {
		t.Fatalf("source echo wrong:\n%s", res.Text)
	}
}

func TestReduceRubocopFoldsRepeats(t *testing.T) {
	var b strings.Builder
	b.WriteString("Inspecting 1 file\n\nOffenses:\n\n")
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "big.rb:%d:5: C: Naming/VariableNumber: Use normalcase for method name numbers.\n", i*3+1)
		fmt.Fprintf(&b, "def m%d\n", i)
		b.WriteString("    ^^^\n")
	}
	res := ReduceForTest("rubocop", []byte(b.String()))
	if !strings.Contains(res.Text, "convention Naming/VariableNumber: Use normalcase for method name numbers.") ||
		!strings.Contains(res.Text, "(×200)") {
		t.Fatalf("rubocop repeats not folded:\n%s", res.Text)
	}
}

func TestReduceRubocopJSONKeepsEveryOffense(t *testing.T) {
	raw := `{"metadata":{},"files":[{"path":"f.rb","offenses":[{"severity":"convention",
	"message":"Style/Documentation: Missing top-level documentation comment for class Foo.",
	"cop_name":"Style/Documentation","location":{"start_line":8,"line":8,"column":1}}]}],
	"summary":{"offense_count":1}}`
	res := ReduceForTest("rubocop-json", []byte(raw))
	if !strings.Contains(res.Text, "f.rb:8:1: convention: Style/Documentation: Missing top-level documentation comment for class Foo.") {
		t.Fatalf("rubocop json summary wrong:\n%s", res.Text)
	}
}

func TestReduceRubocopRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", `{"files":[]}`} {
		if r := ReduceForTest("rubocop", []byte(in)); r.Text != "" {
			t.Fatalf("foreign rubocop input claimed: %q", r.Text)
		}
	}
}

func TestPlanRubocop(t *testing.T) {
	if p, ok := Analyze([]string{"rubocop", "f.rb"}); !ok || p.Name != "rubocop" {
		t.Fatalf("rubocop plan: %v %q", ok, p.Name)
	}
	if p, ok := Analyze([]string{"rubocop", "--format", "json", "f.rb"}); !ok || p.Name != "rubocop" {
		t.Fatalf("rubocop json plan: %v %q", ok, p.Name)
	}
}
