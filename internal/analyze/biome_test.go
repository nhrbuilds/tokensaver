package analyze

import (
	"strings"
	"testing"
)

// biomeJSON is a report with two files worth of diagnostics.
const biomeJSON = `{"summary":{"changed":0,"unchanged":1,"matches":0,"errors":1,"warnings":2,"infos":0},
"diagnostics":[
{"severity":"warning","message":"This let declares a variable that is only assigned once.","category":"lint/style/useConst","location":{"path":"a.js","start":{"line":2,"column":1},"end":{"line":2,"column":4}}},
{"severity":"warning","message":"This variable x is unused.","category":"lint/correctness/noUnusedVariables","location":{"path":"a.js","start":{"line":2,"column":5},"end":{"line":2,"column":6}}},
{"severity":"error","message":"Do not use Number as a constructor.","category":"lint/suspicious/noConstructorReturn","location":{"path":"b.js","start":{"line":9,"column":3},"end":{"line":9,"column":10}}}
],"command":"check"}`

func TestReduceBiomeKeepsEveryDiagnostic(t *testing.T) {
	res := ReduceForTest("biome", []byte(biomeJSON))
	for _, needle := range []string{
		"a.js:2:1: warning lint/style/useConst: This let declares a variable that is only assigned once.",
		"a.js:2:5: warning lint/correctness/noUnusedVariables: This variable x is unused.",
		"b.js:9:3: error lint/suspicious/noConstructorReturn: Do not use Number as a constructor.",
		"3 diagnostic(s) (1 errors, 2 warnings, 0 infos)",
	} {
		if !strings.Contains(res.Text, needle) {
			t.Fatalf("biome summary dropped %q:\n%s", needle, res.Text)
		}
	}
}

func TestReduceBiomeFoldsRepeats(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"summary":{"errors":0,"warnings":100,"infos":0},"diagnostics":[`)
	for i := 0; i < 100; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"severity":"warning","message":"This variable is unused.","category":"lint/correctness/noUnusedVariables","location":{"path":"a.js","start":{"line":`)
		b.WriteString(itoaLocal(i*2 + 3))
		b.WriteString(`,"column":5}}}`)
	}
	b.WriteString(`]}`)
	res := ReduceForTest("biome", []byte(b.String()))
	if !strings.Contains(res.Text, "(×100)") {
		t.Fatalf("biome repeats not folded:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "100 diagnostic(s)") {
		t.Fatalf("biome count line wrong:\n%s", res.Text)
	}
}

func itoaLocal(n int) string {
	if n == 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestReduceBiomeRejectsForeign(t *testing.T) {
	for _, in := range []string{"", "hello world\n", `{"summary":{},"diagnostics":[]}`, `[]`} {
		if r := ReduceForTest("biome", []byte(in)); r.Text != "" {
			t.Fatalf("foreign biome input claimed: %q", r.Text)
		}
	}
}

// Biome's text reporter hides diagnostics, so the analyzer must request the
// JSON reporter and the flag must follow the subcommand.
func TestPlanBiome(t *testing.T) {
	p, ok := Analyze([]string{"biome", "check", "src"})
	if !ok || p.Name != "biome" {
		t.Fatalf("biome plan: %v %q", ok, p.Name)
	}
	if strings.Join(p.Argv, " ") != "biome check --reporter=json src" {
		t.Fatalf("--reporter must follow the subcommand, got %q", p.Argv)
	}
	// A leading flag before the subcommand is skipped.
	p, ok = Analyze([]string{"biome", "--verbose", "check", "src"})
	if !ok || strings.Join(p.Argv, " ") != "biome --verbose check --reporter=json src" {
		t.Fatalf("leading flag handling wrong: %v %q", ok, p.Argv)
	}
	// A user-chosen reporter is honored: the analyzer stands down.
	if _, ok := Analyze([]string{"biome", "check", "--reporter=github", "src"}); ok {
		t.Fatal("user reporter must not be summarized")
	}
}
