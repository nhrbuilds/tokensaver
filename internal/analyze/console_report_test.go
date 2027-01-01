package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestConsoleFileReports(t *testing.T) {
	var ts, lint strings.Builder
	for i := 10; i < 21; i++ {
		fmt.Fprintf(&lint, "\nsrc/phase%d.js\n", i)
		for k := 20; k < 42; k++ {
			fmt.Fprintf(&lint, "  %d:7  error  'unit%d_%d' is not referenced  sample-rule\n", k, i, k-8)
			fmt.Fprintf(&ts, "src/phase%d.ts(%d,9): error TS1234: Unsupported field.\n", i, k)
		}
		if i == 14 {
			lint.WriteString("  43:7  warning  Check this one  single-rule\n")
		}
		fmt.Fprintf(&ts, "src/phase%d.ts(46,7): error TS2311: Missing binding 'item%d'.\n", i, i)
	}
	lint.WriteString("\n✖ 243 problems (242 errors, 1 warning)\n")
	for _, tc := range []struct {
		name, raw string
		normal    Result
		one       string
	}{
		{"eslint", lint.String(), reduceEslint([]byte(lint.String())), "  43:7  warning  Check this one  single-rule"},
		{"tsc", ts.String(), reduceTsc([]byte(ts.String())), "TS2311"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.raw)
			view, ok := ConsoleReport(raw, []byte(tc.normal.Text), tc.name)
			if !ok || !strings.Contains(view, guard.FileNumber) || strings.Count(view, tc.one) != 1 || strings.Count(view, "src/phase") != 11 || !guard.ExactFindings(tc.raw, view) || guard.Hides(raw, []byte(view)) {
				t.Fatal(view)
			}
			for _, frag := range []string{"N=10 ", tc.one, guard.FileNumber, "[findings]", "src/phase13", "[repeat "} {
				corrupted := strings.Replace(view, frag, "missing", 1)
				if corrupted == view || guard.ExactFindings(tc.raw, corrupted) || !guard.Hides(raw, []byte(corrupted)) {
					t.Errorf("accepted change to %q", frag)
				}
			}
			if got, ok := ConsoleSeries(raw, []byte(tc.normal.Text)); ok && strings.Contains(got, guard.FindingsPrefix) {
				t.Fatal("generic mode grouped errors")
			}
		})
	}
	for _, bad := range []string{strings.Replace(ts.String(), "TS1234", "TS1235", 1), strings.Replace(ts.String(), "item10", "item⟦N⟧", 1), ts.String() + "warning: check context\n"} {
		if groupFindings(bad, bad, "tsc") != "" {
			t.Fatal("accepted differing report")
		}
	}
}

func TestConsoleCommitSeries(t *testing.T) {
	var b strings.Builder
	for n := 24; n >= 7; n-- {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "commit %040x\nAuthor: A\nDate:   yesterday\n\n    Rebuild portion %02d\n\n    Additional explanation for migration %02d.\n", n, n, n)
	}
	raw := b.String()
	view := commitSeries(raw)
	if view == "" || !strings.Contains(view, "N=07 commit") || !guard.ExactCommits(raw, view) {
		t.Fatal(view)
	}
	for _, key := range []string{"N=07", "commit 0", "[shared text]", "migration", guard.FileNumber} {
		bad := strings.Replace(view, key, "changed", 1)
		if bad == view || guard.ExactCommits(raw, bad) {
			t.Fatal(key)
		}
	}
	for _, s := range []string{"warning: issue", "Rebuild portion 8", "Rebuild portion ⟦N⟧", "Rebuild other"} {
		if got := commitSeries(strings.Replace(raw, "Rebuild portion", s, 1)); got != "" {
			t.Fatal(got)
		}
	}
}

func TestConsoleIrregularIDs(t *testing.T) {
	var b strings.Builder
	for i := range 50 {
		fmt.Fprintf(&b, "worker=%s assigned to batch%04d in queue engine with quota %d seconds\n", fmt.Sprintf("agent%02xend", i*53), i+3, 640-i*3)
	}
	raw := b.String()
	view, ok := ConsoleReport([]byte(raw), []byte(raw), "")
	if !ok || !strings.Contains(view, "advance ranges") || !strings.Contains(view, "⟨0003..0052 step +1⟩") || !strings.Contains(view, "⟨640..493 step -3⟩") || !guard.ExactRows(raw, view) {
		t.Fatal(view)
	}
	if _, ok := guard.ExpandPacked(view, len(raw), true); ok {
		t.Fatal("extended the standalone format")
	}
	for _, field := range []string{"0003", "step -3", "agent00end", "⟨1⟩", "0052", " and advance ranges together"} {
		bad := strings.Replace(view, field, "", 1)
		if bad == view || guard.ExactRows(raw, bad) {
			t.Error(field)
		}
	}
}
