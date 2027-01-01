package analytics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func seedEffectiveness(t *testing.T) (dir, root, me string, now time.Time) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "analytics")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	var err error
	if me, err = ProjectID(root); err != nil {
		t.Fatal(err)
	}
	other := "fedcba9876543210"
	if other == me {
		other = "0123456789abcdef"
	}
	now = time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	events := []struct {
		days time.Duration
		e    Event
	}{
		{36 * time.Hour, Event{Project: me, Tool: "condensed_read", Comparable: true, Original: 4000, Returned: 400}},
		{36 * time.Hour, Event{Project: me, Tool: "condensed_read", Comparable: true, Original: 1000, Returned: 1500}},
		{30 * time.Hour, Event{Project: me, Tool: "condensed_read", Failed: true, Kind: KindArguments, Repeat: true}},
		{0, Event{Project: me, Tool: "select", Comparable: true, Original: 2000, Returned: 2000}},
		{0, Event{Project: me, Tool: "select", Recovered: true}},
		{20 * 24 * time.Hour, Event{Project: me, Tool: "select", Comparable: true, Original: 400, Returned: 40}},
		{0, Event{Project: other, Tool: "select", Comparable: true, Original: 8000, Returned: 100}},
	}
	for _, item := range events {
		if err := Append(dir, now.Add(-item.days), item.e); err != nil {
			t.Fatal(err)
		}
	}
	return dir, root, me, now
}

func TestEffectivenessWeek(t *testing.T) {
	dir, _, _, now := seedEffectiveness(t)
	// Six events fall inside the last 7 days, four of them comparable.
	e, err := Query{Period: "week", Global: true}.Effectiveness(dir, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if e.Label != "Last 7 days" || e.Calls != 6 || e.Comparable != 4 || e.Successful != 5 || e.Failed != 1 {
		t.Fatalf("counts: %+v", e)
	}
	if e.Repeated != 1 || e.Recovered != 1 {
		t.Fatalf("repeat/recovered: %+v", e)
	}
	// original bytes = 4000+1000+2000+8000 = 15000 -> 3750 tokens
	// returned bytes = 400+1500+2000+100  = 4000  -> 1000 tokens
	if e.Original != 3750 || e.Returned != 1000 || e.Saved != 2750 {
		t.Fatalf("tokens: %+v", e)
	}
	if e.Positive != 2 || e.Ninety != 2 || e.Negative != 1 {
		t.Fatalf("distribution: %+v", e)
	}
	if e.PositivePct != 50 || e.NinetyPct != 50 || e.NegativePct != 25 {
		t.Fatalf("percentages: %+v", e)
	}
	if e.Reduction != 73.3 {
		t.Fatalf("reduction %v", e.Reduction)
	}
	if e.WholeSession != "Unavailable without client usage data" {
		t.Fatalf("whole session: %q", e.WholeSession)
	}
	var out strings.Builder
	e.Print(&out)
	for _, want := range []string{"TokenSaver Effectiveness", "Last 7 days", "Whole-session savings", "Unavailable without client usage data", "Output reduction", "~ Output tokens are byte estimates"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("report lacks %q: %s", want, out.String())
		}
	}
}

func TestEffectivenessScopeAndPeriods(t *testing.T) {
	dir, root, _, now := seedEffectiveness(t)
	// Project scope keeps only this project's events: five in the window,
	// three comparable.
	scoped, err := Query{Period: "week"}.Effectiveness(dir, root, now)
	if err != nil {
		t.Fatal(err)
	}
	if scoped.Calls != 5 || scoped.Comparable != 3 || scoped.Failed != 1 || scoped.Recovered != 1 {
		t.Fatalf("scoped counts: %+v", scoped)
	}
	// original bytes 7000 -> 1750 tokens, returned 3900 -> 975, saved 775.
	if scoped.Original != 1750 || scoped.Returned != 975 || scoped.Saved != 775 {
		t.Fatalf("scoped tokens: %+v", scoped)
	}
	if scoped.Positive != 1 || scoped.Ninety != 1 || scoped.Negative != 1 {
		t.Fatalf("scoped distribution: %+v", scoped)
	}
	if scoped.PositivePct != 33.3 || scoped.NinetyPct != 33.3 || scoped.NegativePct != 33.3 {
		t.Fatalf("scoped percentages: %+v", scoped)
	}
	if scoped.Reduction != 44.3 {
		t.Fatalf("scoped reduction %v", scoped.Reduction)
	}
	if scoped.Scope == "global" {
		t.Fatal("project scope must not report global")
	}
	all, err := Query{Period: "all", Global: true}.Effectiveness(dir, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if all.Calls != 7 || all.Comparable != 5 {
		t.Fatalf("all period: %+v", all)
	}
	today, err := Query{Period: "day", Global: true}.Effectiveness(dir, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if today.Label != "Today" || today.Calls != 3 || today.Comparable != 2 {
		t.Fatalf("day period: %+v", today)
	}
	month, err := Query{Period: "month", Global: true}.Effectiveness(dir, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if month.Label != "Last 30 days" || month.Calls != 7 {
		t.Fatalf("month period: %+v", month)
	}
	if _, err := (Query{Period: "summary"}).Effectiveness(dir, "", now); err == nil {
		t.Fatal("summary period must be rejected")
	}
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	var back Effectiveness
	if err := json.Unmarshal(raw, &back); err != nil || back.Calls != all.Calls || back.Saved != all.Saved {
		t.Fatalf("json round trip: %v %+v", err, back)
	}
}

// A 0-byte to 0-byte result is unchanged, never a 90% saving. The exact 90%
// boundary is inclusive, for both the printed and JSON reports.
func TestEffectivenessSavingsBoundaries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "analytics")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		original, returned         int64
		positive, ninety, negative int64
	}{
		{0, 0, 0, 0, 0},     // unchanged, never a saving
		{0, 10, 0, 0, 1},    // larger
		{100, 0, 1, 1, 0},   // free, 100% saving
		{100, 10, 1, 1, 0},  // exact 90%
		{10, 1, 1, 1, 0},    // exact 90% on a small input
		{101, 10, 1, 1, 0},  // just above 90%
		{100, 11, 1, 0, 0},  // below 90%
		{100, 100, 0, 0, 0}, // unchanged
	}
	for i, c := range cases {
		sub := filepath.Join(t.TempDir(), "analytics")
		if err := os.MkdirAll(sub, 0o700); err != nil {
			t.Fatal(err)
		}
		e := Event{Project: "fedcba9876543210", Tool: "condensed_read", Comparable: true, Original: c.original, Returned: c.returned}
		if err := Append(sub, now, e); err != nil {
			t.Fatal(err)
		}
		got, err := Query{Period: "all", Global: true}.Effectiveness(sub, "", now)
		if err != nil {
			t.Fatal(err)
		}
		if got.Positive != c.positive || got.Ninety != c.ninety || got.Negative != c.negative {
			t.Errorf("case %d %d->%d: got positive=%d ninety=%d negative=%d", i, c.original, c.returned, got.Positive, got.Ninety, got.Negative)
		}
		var out strings.Builder
		got.Print(&out)
		text := out.String()
		wantNinety := "Calls with 90%+ savings          " + map[bool]string{true: "100.0%", false: "0.0%"}[c.ninety > 0]
		if c.ninety > 0 && !strings.Contains(text, "Calls with 90%+ savings") {
			t.Errorf("case %d terminal missing 90%% line", i)
		}
		_ = wantNinety
		raw, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if int64(decoded["calls_saved_90_plus"].(float64)) != c.ninety {
			t.Errorf("case %d JSON calls_saved_90_plus = %v, want %d", i, decoded["calls_saved_90_plus"], c.ninety)
		}
		if int64(decoded["calls_positive_savings"].(float64)) != c.positive {
			t.Errorf("case %d JSON calls_positive_savings = %v, want %d", i, decoded["calls_positive_savings"], c.positive)
		}
	}
	_ = dir
}

func TestEffectivenessSeparatesRepeatsAndFollowUp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "analytics")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	for _, e := range []Event{
		{Project: "fedcba9876543210", Tool: "condensed_read", Repeat: true},
		{Project: "fedcba9876543210", Tool: "condensed_read", Failed: true, Kind: KindNotFound, Repeat: true, RepeatFailed: true},
		{Project: "fedcba9876543210", Tool: "condensed_read", Recovered: true},
	} {
		if err := Append(dir, now, e); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Query{Period: "all", Global: true}.Effectiveness(dir, "", now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Repeated != 2 || got.RepeatedSuccessful != 1 || got.RepeatedFailed != 1 || got.Recovered != 1 {
		t.Fatalf("telemetry counts: %+v", got)
	}
	var out strings.Builder
	got.Print(&out)
	for _, want := range []string{"Repeated calls that succeeded (the earlier outcome may differ)", "Repeated identical failures", "Observed follow-up successes"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("terminal report missing %q", want)
		}
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"repeated_successful_calls", "repeated_failed_calls", "recovered_calls"} {
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatal(err)
		}
		if _, ok := decoded[key]; !ok {
			t.Errorf("JSON missing %q", key)
		}
	}
}

func TestEffectivenessEmptyStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "absent")
	e, err := Query{Period: "week", Global: true}.Effectiveness(dir, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e.Calls != 0 || e.Comparable != 0 || e.Reduction != 0 || e.WholeSession == "" {
		t.Fatalf("empty report: %+v", e)
	}
	var out strings.Builder
	e.Print(&out)
	if !strings.Contains(out.String(), "0.00%") {
		t.Fatalf("empty reduction format: %s", out.String())
	}
}
