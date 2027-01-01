package analyze

import (
	"fmt"
	"strings"
	"testing"
)

// containsArg reports whether argv carries an exact argument.
func containsArg(argv []string, want string) bool {
	for _, a := range argv {
		if a == want {
			return true
		}
	}
	return false
}

// ── ruff ──────────────────────────────────────────────────────────────────

const ruffJSON = `[
 {"code":"I001","message":"Import block is un-sorted or un-formatted","filename":"/x/big.py","location":{"row":1,"column":1},"end_location":{"row":1,"column":10},"fix":null},
 {"cell":null,"code":"F401","message":"` + "`os`" + ` imported but unused","filename":"/x/big.py","location":{"row":1,"column":8},"end_location":{"row":1,"column":10},"fix":{}},
 {"code":"F841","message":"Local variable ` + "`x0`" + ` is assigned to but never used","filename":"/x/big.py","location":{"row":4,"column":5},"end_location":{"row":4,"column":7},"fix":null}
]`

func TestReduceRuffKeepsEveryIssue(t *testing.T) {
	res := ReduceForTest("ruff", []byte(ruffJSON))
	if !strings.Contains(res.Text, "3 issue(s)") {
		t.Fatalf("count line wrong:\n%s", res.Text)
	}
	for _, needle := range []string{
		"/x/big.py:1:1: I001  Import block is un-sorted or un-formatted",
		"/x/big.py:1:8: F401  `os` imported but unused",
		"/x/big.py:4:5: F841  Local variable `x0` is assigned to but never used",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("ruff summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceRuffCollapsesRepeats(t *testing.T) {
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i < 50; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"code":"F401","message":"unused import","filename":"/x/a.py","location":{"row":%d,"column":1},"end_location":{"row":%d,"column":2},"fix":null}`, i+1, i+1)
	}
	b.WriteString("]")
	res := ReduceForTest("ruff", []byte(b.String()))
	if !strings.Contains(res.Text, "(×50)") || !strings.Contains(res.Text, "a.py:1-50") {
		t.Fatalf("ruff repeats not collapsed:\n%s", res.Text)
	}
}

func TestReduceRuffRejectsForeign(t *testing.T) {
	for _, in := range []string{`[{"foo":1}]`, `{}`, `nope`, ``} {
		if r := ReduceForTest("ruff", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}

func TestPlanRuff(t *testing.T) {
	p, ok := Analyze([]string{"ruff", "check", "big.py"})
	if !ok || p.Name != "ruff" {
		t.Fatalf("ruff plan: %v %+v", ok, p)
	}
	if !containsArg(p.Argv, "--output-format=json") {
		t.Fatalf("ruff must request JSON: %v", p.Argv)
	}
	// Only the check subcommand emits diagnostics.
	if _, ok := Analyze([]string{"ruff", "format", "big.py"}); ok {
		t.Fatal("ruff format must not be claimed")
	}
	if _, ok := Analyze([]string{"ruff", "check", "--output-format", "concise"}); ok {
		t.Fatal("a user-chosen output format must be honored, not summarized")
	}
}

// ── shellcheck ────────────────────────────────────────────────────────────

const shellcheckJSON = `[
 {"file":"big.sh","line":2,"endLine":2,"column":1,"endColumn":3,"level":"warning","code":2034,"message":"x0 appears unused. Verify use (or export if used externally).","fix":null},
 {"file":"big.sh","line":3,"endLine":3,"column":6,"endColumn":17,"level":"warning","code":2154,"message":"undefined0 is referenced but not assigned.","fix":null},
 {"file":"big.sh","line":3,"endLine":3,"column":6,"endColumn":17,"level":"info","code":2086,"message":"Double quote to prevent globbing and word splitting.","fix":null}
]`

func TestReduceShellcheckKeepsEveryIssue(t *testing.T) {
	res := ReduceForTest("shellcheck", []byte(shellcheckJSON))
	if !strings.Contains(res.Text, "3 issue(s)") {
		t.Fatalf("count line wrong:\n%s", res.Text)
	}
	for _, needle := range []string{
		"big.sh:2:1: warning  SC2034",
		"big.sh:3:6: warning  SC2154",
		"big.sh:3:6: info  SC2086",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("shellcheck summary dropped %q:\n%s", needle, res.Text)
		}
	}
	// Warnings come before info.
	if strings.Index(res.Text, "SC2154") > strings.Index(res.Text, "SC2086") {
		t.Fatalf("warnings should be listed before info:\n%s", res.Text)
	}
}

func TestReduceShellcheckRejectsForeign(t *testing.T) {
	for _, in := range []string{`[{"foo":1}]`, `{}`, `nope`, ``} {
		if r := ReduceForTest("shellcheck", []byte(in)); r.Text != "" {
			t.Fatalf("foreign input claimed: %q", r.Text)
		}
	}
}

func TestPlanShellcheck(t *testing.T) {
	p, ok := Analyze([]string{"shellcheck", "script.sh"})
	if !ok || p.Name != "shellcheck" {
		t.Fatalf("shellcheck plan: %v %+v", ok, p)
	}
	if !containsArg(p.Argv, "--format=json") {
		t.Fatalf("shellcheck must request JSON: %v", p.Argv)
	}
	if _, ok := Analyze([]string{"shellcheck", "-f", "gcc", "script.sh"}); ok {
		t.Fatal("a user-chosen format must be honored, not summarized")
	}
}
