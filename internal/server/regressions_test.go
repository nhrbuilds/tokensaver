package server

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/condense"
	"tokensaver/internal/guard"
)

// Plan 7.4: a question asking for every call site is answered with complete
// enumeration in the verified reversible notation, or refused when the budget
// cannot hold it. It never returns a silent sample.
func TestExhaustiveCallQuestionEnumeratesEverySite(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	b.WriteString("package ledger\n\nvar limit = 40\n\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&b, "func step%02d(n int) int {\n\treturn updateLedger(n, limit)\n}\n\n", i)
	}
	b.WriteString("func updateLedger(n, max int) int {\n\tif n > max {\n\t\treturn max\n\t}\n\treturn n\n}\n")
	putBriefFile(t, c, "callers.go", b.String())
	got, err := c.AutoBrief(t.Context(), "List every call to updateLedger in callers.go.", true)
	if err != nil {
		t.Fatal(err)
	}
	// The repeated functions are carried by the verified repeat/series
	// notation, so expanding it must reproduce all 30 call sites.
	var evidence []string
	for line := range strings.SplitSeq(got, "\n") {
		if rest, ok := strings.CutPrefix(line, "> "); ok {
			evidence = append(evidence, rest)
		} else if strings.TrimSpace(line) == ">" {
			evidence = append(evidence, "")
		}
	}
	if len(evidence) == 0 || !strings.Contains(got, "[repeat ") {
		t.Fatalf("exhaustive view dropped the repeat notation:\n%s", got)
	}
	expanded, ok := guard.ExpandSeries(strings.Join(evidence, "\n")+"\n", 1<<20)
	if !ok {
		t.Fatalf("exhaustive view is not the verified notation:\n%s", got)
	}
	if n := strings.Count(expanded, "return updateLedger(n, limit)"); n != 30 {
		t.Fatalf("expanded view holds %d call sites, want 30:\n%s", n, expanded)
	}
	if !strings.Contains(expanded, "func updateLedger(n, max int) int") || !strings.Contains(expanded, "func step29(") {
		t.Fatalf("expanded view lost its declarations:\n%s", expanded)
	}
	// Under a budget it cannot fit, the brief refuses rather than sampling.
	c.Limits = condense.Limits{Chars: 600, Lines: 14}
	small, err := c.AutoBrief(t.Context(), "List every call to updateLedger in callers.go.", true)
	if err == nil || small != "" {
		t.Fatalf("budgeted exhaustive question returned a partial view: %q %v", small, err)
	}
	if !strings.Contains(err.Error(), "exceeds output budget") {
		t.Fatal(err)
	}
}

// A pathless question about callers goes through the indexed reference path
// and still names every caller rather than a sample.
func TestExhaustiveCallersQuestionListsEveryCaller(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	b.WriteString("package ledger\n\n")
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&b, "func site%02d() int {\n\treturn auditWrite(%d)\n}\n\n", i, i)
	}
	b.WriteString("func auditWrite(n int) int {\n\treturn n\n}\n")
	putBriefFile(t, c, "audit.go", b.String())
	got, err := c.AutoBrief(t.Context(), "Find all callers of auditWrite.", true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		caller := fmt.Sprintf("site%02d", i)
		if !strings.Contains(got, caller) {
			t.Fatalf("caller %s missing from the exhaustive view:\n%s", caller, got)
		}
	}
}

// Plan 7.3: a question about runtime behaviour is not answered from
// declarations alone. Without the experimental trace it is refused with
// guidance; with TraceInputs the evidence carries the call chain the local
// bindings and the state-changing lines.
func TestStatefulQuestionRequiresTraceAndCarriesStateTransitions(t *testing.T) {
	c := autoFixture(t)
	const src = "class Ring:\n    def __init__(self):\n        self.total = 0\n\n    def add(self, n):\n        self.total += n\n        return self.total\n\ndef first(x):\n    r = Ring()\n    r.add(x)\n    r.add(3)\n    return r.total\n\ndef second(x):\n    return x + 3\n"
	putBriefFile(t, c, "ring.py", src)
	const task = "Compare first and second on 2."
	if got, err := c.AutoBrief(t.Context(), task, true); err == nil || got != "" || !strings.Contains(err.Error(), "--trace-inputs") {
		t.Fatalf("stateful question answered without a trace: %q %v", got, err)
	}
	c.TraceInputs = true
	got, err := c.AgentBriefs(t.Context(), []string{task}, "codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"self.total += n",
		"r.add(x)",
		"r.add(3)",
		"return r.total",
		"def second(x)",
		"check missing dependencies",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("stateful trace missing %q:\n%s", want, got)
		}
	}
}
