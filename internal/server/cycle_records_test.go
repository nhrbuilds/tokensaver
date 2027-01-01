package server

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/analyze"
)

func TestNumberedCycleDraft(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	for i := range 760 {
		fmt.Fprintf(&b, "INFO batch=%04d partition=%d wait_ms=%d\n", i, i%11, i%17)
		if i == 203 {
			b.WriteString("ERROR worker stopped in dispatch.go:53\n")
		}
	}
	raw := b.String()
	for _, ext := range []string{".log", ".out", ".csv", ".tsv", ".jsonl", ".ndjson", ".err"} {
		path := "worker" + ext
		putBriefFile(t, c, path, raw)
		got, err := c.JSONAnswerBrief(t.Context(), []string{"Look up batch 0137 in " + path, "Find batch 0328 in " + path}, "claude")
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{"For 1, 2", "cycles restart independently", "[cycles ", "ERROR worker stopped in dispatch.go:53", "INFO batch=0137 ", "INFO batch=0328 "} {
			if !strings.Contains(got, s) {
				t.Fatalf("missing %q in draft %q", s, got)
			}
		}
		view := viewText(t, c, CondenseInput{Op: "pack", Path: path, Match: "batch=0137"})
		if restored, err := analyze.UnpackText(view); err != nil || restored != raw || !strings.Contains(view, "INFO batch=0137 ") {
			t.Fatal(err)
		}
	}
}

func TestCycleFitsBothPageBudgets(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	for i := range 96 {
		fmt.Fprintf(&b, "deployment replica-%06d active on node-%02d\n", i, i%6)
	}
	raw := b.String()
	putBriefFile(t, c, "nodes.txt", raw)
	for _, lines := range []int{40, 200} {
		c.Limits.Lines = lines
		text := viewText(t, c, CondenseInput{Op: "pack", Path: "nodes.txt", Since: "page"})
		if got, err := analyze.UnpackText(text); err != nil || got != raw || !strings.Contains(text, "[cycles 96 × 1 lines") || !fits(text, c.Limits) {
			t.Fatal(lines, err, text)
		}
	}
}
