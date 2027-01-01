package analytics

import (
	"strings"
	"testing"
)

// A call that succeeds after a failed call of the same operation is counted
// as recovered, in totals and in the printed report.
func TestRecoveredTotals(t *testing.T) {
	var totals Totals
	totals.Add(Event{Tool: "condensed_read", Failed: true, Kind: KindNotFound})
	totals.Add(Event{Tool: "condensed_read", Recovered: true})
	totals.Add(Event{Tool: "condensed_read"})
	if totals.Calls != 3 || totals.Errors != 1 || totals.Recovered != 1 {
		t.Fatalf("%+v", totals)
	}
	report := Report{Scope: "x", Date: "2026-01-01", Period: "all", Rows: []Row{{"all", totals}}}
	var out strings.Builder
	report.Print(&out)
	if !strings.Contains(out.String(), "Observed follow-up success after a failure (a later call of the same operation succeeded; recovery is not proven): all 1") {
		t.Fatalf("%s", out.String())
	}
	failed := Totals{}
	failed.Add(Event{Tool: "condensed_read", Failed: true})
	report.Rows = []Row{{"all", failed}}
	out.Reset()
	report.Print(&out)
	if strings.Contains(out.String(), "Observed follow-up success") {
		t.Fatalf("a report without recoveries must stay quiet: %s", out.String())
	}
}
