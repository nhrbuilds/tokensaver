package analytics

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCalendarAndScopes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	now := time.Date(2026, 1, 1, 0, 30, 0, 0, time.FixedZone("local", 21600))
	root := t.TempDir()
	id, _ := ProjectID(root)
	other, _ := ProjectID(t.TempDir())
	for _, item := range []struct {
		days    int
		project string
	}{{-4, id}, {-3, id}, {0, id}, {0, other}} {
		if err := Append(dir, now.AddDate(0, 0, item.days), Event{Project: item.project, Tool: "read", Comparable: true, Original: 100, Returned: 20, SavedCalls: 2}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := (Query{}).Report(dir, root, now, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, n := range []int64{1, 2, 1, 3} {
		v := r.Rows[i]
		if v.Calls != n || v.SavedCalls != 2*n || v.Tokens != 20*n || v.Reduction != 80 {
			t.Fatal(v)
		}
	}
	r, err = (Query{Global: true, By: "month"}).Report(dir, root, now, 1)
	if err != nil || !r.Truncated || r.Rows[0].Calls != 4 || r.Rows[1].Label != "2026-01" || r.Rows[1].Calls != 2 {
		t.Fatal(r, err)
	}
	r, err = (Query{Date: "2025-12-28", Period: "day"}).Report(dir, root, now, 0)
	if err != nil || r.Rows[0].Calls != 1 {
		t.Fatal(r, err)
	}
}

func TestImpact(t *testing.T) {
	dir, root, now := filepath.Join(t.TempDir(), "data"), t.TempDir(), time.Now()
	id, err := ProjectID(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Event{
		{Comparable: true, Original: 100, Returned: 10, Failed: true},
		{Comparable: true, Original: 99, Returned: 10},
		{Comparable: true, Original: 100, Returned: 50},
		{Comparable: true, Original: 99, Returned: 50},
		{Comparable: true, Original: 1, Returned: 0},
		{Comparable: true},
		{Comparable: true, Returned: 5},
		{Original: 100, Returned: 1},
	} {
		e.Project, e.Tool = id, "run"
		if err := Append(dir, now, e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := (Query{By: "impact"}).Report(dir, root, now, 12)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"all": 8, "unmeasured": 1, "unchanged": 1, "larger": 1,
		"saved-under-50": 1, "saved-50-to-90": 2, "saved-90-plus": 2}
	if len(r.Rows) != len(want) || r.Rows[0].Compared != 7 {
		t.Fatal(r)
	}
	for _, row := range r.Rows {
		if want[row.Label] != row.Calls || row.Label == "saved-90-plus" && row.Errors != 1 {
			t.Fatal(row)
		}
		delete(want, row.Label)
	}
}

func TestParallelAppends(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	now := time.Now()
	id, _ := ProjectID(dir)
	var wg sync.WaitGroup
	for i := 0; i < 80; i++ {
		wg.Go(func() {
			if err := Append(dir, now, Event{Project: id, Tool: "cached_read", Cache: "hit", Original: 4, Returned: 12, Comparable: true}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	f, err := os.OpenFile(filepath.Join(dir, now.Format(time.DateOnly)+".jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("broken\n")
	f.Close()
	r, err := (Query{Global: true, Period: "all"}).Report(dir, "", now, 0)
	if err != nil || r.Rows[0].Hits != 80 || r.Rows[0].Tokens != -160 || r.Skipped != 1 {
		t.Fatal(r, err)
	}
}

func TestBreakdownByFilter(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	now := time.Date(2026, 1, 5, 12, 0, 0, 0, time.Local)
	root := t.TempDir()
	id, _ := ProjectID(root)
	events := []Event{
		{Project: id, Tool: "run", Filter: "make", Comparable: true, Original: 1000, Returned: 400},
		{Project: id, Tool: "run", Filter: "make", Comparable: true, Original: 100, Returned: 100},
		{Project: id, Tool: "run", Filter: "generic", Comparable: true, Original: 200, Returned: 50},
		{Project: id, Tool: "run", Filter: "", Comparable: true, Original: 300, Returned: 300},
	}
	for _, e := range events {
		if err := Append(dir, now, e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := (Query{Period: "all", By: "filter"}).Report(dir, root, now, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 4 || r.Rows[0].Label != "all" {
		t.Fatalf("expected a totals row plus 3 breakdown rows, got %v", r.Rows)
	}
	byName := map[string]Totals{}
	for _, row := range r.Rows[1:] {
		byName[row.Label] = row.Totals
	}
	m := byName["make"]
	if m.Calls != 2 || m.Original != 1100 || m.Returned != 500 {
		t.Fatalf("make row: %+v", m)
	}
	if m.Reduction != 54.5 {
		t.Fatalf("make reduction = %v, want 54.5", m.Reduction)
	}
	if g := byName["generic"]; g.Calls != 1 || g.Reduction != 75 {
		t.Fatalf("generic row: %+v", g)
	}
	if raw := byName["raw"]; raw.Calls != 1 || raw.Reduction != 0 || raw.Original != 300 {
		t.Fatalf("raw passthrough row: %+v", raw)
	}
	// An invalid breakdown is still rejected.
	if _, err := (Query{Period: "all", By: "nonsense"}).Report(dir, root, now, 0); err == nil {
		t.Fatal("invalid breakdown accepted")
	}
}

func TestErrorBreakdownAndRepeats(t *testing.T) {
	dir, root := filepath.Join(t.TempDir(), "analytics"), t.TempDir()
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id, err := ProjectID(root)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, e := range []Event{
		{Tool: "read"},
		{Tool: "read", Failed: true, Kind: KindNotFound},
		{Tool: "read", Failed: true, Kind: KindNotFound, Repeat: true},
		{Tool: "brief", Failed: true}, // written before categories existed
	} {
		e.Project = id
		if err := Append(dir, now, e); err != nil {
			t.Fatal(err)
		}
	}
	r, err := (Query{Period: "all", By: "error"}).Report(dir, root, now, 0)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, row := range r.Rows[1:] {
		labels = append(labels, fmt.Sprintf("%s=%d", row.Label, row.Calls))
	}
	if strings.Join(labels, " ") != "not-found=2 ok=1 unknown=1" || r.Rows[0].Repeats != 1 || r.Rows[0].Errors != 3 {
		t.Fatal(labels, r.Rows[0])
	}
}

// A summary reports repeats for every period, not only today.
func TestRepeatedSuccessAndFailureAreSeparate(t *testing.T) {
	var totals Totals
	totals.Add(Event{Tool: "condensed_read", Repeat: true})
	totals.Add(Event{Tool: "condensed_read", Failed: true, Kind: KindNotFound, Repeat: true, RepeatFailed: true})
	// A failed repeat whose earlier identical call succeeded is not an
	// identical failure.
	totals.Add(Event{Tool: "condensed_read", Failed: true, Kind: KindNotFound, Repeat: true})
	// Legacy events without failure-specific telemetry count only in Repeats.
	totals.Add(Event{Tool: "condensed_read", Failed: true, Kind: KindNotFound, Repeat: true})
	if totals.Repeats != 4 || totals.RepeatedSuccessful != 1 || totals.RepeatedFailed != 1 {
		t.Fatalf("repeat breakdown: %+v", totals)
	}
	r := Report{Scope: "all", Date: "2026-12-31", Period: "all", Rows: []Row{{Label: "all", Totals: Totals{Calls: 4, Repeats: 4, RepeatedSuccessful: 1, RepeatedFailed: 1}}}}
	var out strings.Builder
	r.Print(&out)
	text := out.String()
	for _, want := range []string{
		"Repeated calls (same tool and arguments in one MCP session): all 4",
		"Repeated calls that succeeded (the earlier outcome may differ): all 1",
		"Repeated identical failures (an earlier identical call failed): all 1",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, text)
		}
	}
}

func TestSummaryPrintsRepeatsPerPeriod(t *testing.T) {
	r := Report{Period: "summary", Rows: []Row{
		{Label: "day"}, {Label: "week", Totals: Totals{Repeats: 3}},
		{Label: "month", Totals: Totals{Repeats: 4}}, {Label: "all", Totals: Totals{Repeats: 5}},
	}}
	var out strings.Builder
	r.Print(&out)
	if !strings.Contains(out.String(), "week 3, month 4, all 5") {
		t.Fatal(out.String())
	}
}

// The unknown-split note appears only when some calls lack versioned telemetry.
func TestTextReportsOmitUnknownSplitWhenAllCallsAreVersioned(t *testing.T) {
	var total Totals
	total.Add(Event{V: TelemetryVersion})
	for name, r := range map[string]Report{
		"versioned": {Period: "all", Rows: []Row{{Label: "all", Totals: total}}},
		"empty":     {Period: "all", Rows: []Row{{Label: "all"}}},
	} {
		var out strings.Builder
		r.Print(&out)
		if strings.Contains(out.String(), unknownSplitNote) {
			t.Errorf("%s report claims unknown outcomes:\n%s", name, out.String())
		}
	}
	var out strings.Builder
	Effectiveness{Calls: 1, TelemetryCalls: 1}.Print(&out)
	if strings.Contains(out.String(), unknownSplitNote) {
		t.Errorf("effectiveness report claims unknown outcomes:\n%s", out.String())
	}
}
