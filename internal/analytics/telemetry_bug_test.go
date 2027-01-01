package analytics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Bug conditions for retry telemetry reporting. Events are written as raw
// records so the tests depend only on the stored and printed forms.

var bugDay = time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)

// bugStore writes one versioned event and two records that predate the
// version, all of one repeated operation.
func bugStore(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "analytics")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	records := `{"p":"0123456789abcdef","t":"condensed_read","v":2}
{"p":"0123456789abcdef","t":"condensed_read","r":true}
{"p":"0123456789abcdef","t":"condensed_read","r":true}
`
	path := filepath.Join(dir, bugDay.Format(time.DateOnly)+".jsonl")
	if err := os.WriteFile(path, []byte(records), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func bugReports(t *testing.T) (Report, Effectiveness) {
	t.Helper()
	dir := bugStore(t)
	q := Query{Period: "all", Global: true}
	report, err := q.Report(dir, "", bugDay, 0)
	if err != nil {
		t.Fatal(err)
	}
	effect, err := q.Effectiveness(dir, "", bugDay)
	if err != nil {
		t.Fatal(err)
	}
	if report.Rows[0].Calls != 3 || effect.Calls != 3 {
		t.Fatalf("records not loaded: %+v %+v", report.Rows[0], effect)
	}
	return report, effect
}

// Validates: Requirements 2.5, 2.6
//
// JSON reports state how many calls carry versioned telemetry, so a zero in
// the outcome split is not read as a measurement.
func TestBugReportsStateTelemetryCoverage(t *testing.T) {
	report, effect := bugReports(t)
	for name, value := range map[string]any{"report row": report.Rows[0], "effectiveness": effect} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if got, ok := fields["telemetry_calls"]; !ok || got != float64(1) {
			t.Errorf("%s: telemetry_calls = %v (present %v), want 1", name, got, ok)
		}
	}
}

// Validates: Requirements 2.6
//
// Text reports say for how many calls the outcome split is known.
func TestBugTextReportsStateUnknownOutcomeSplit(t *testing.T) {
	report, effect := bugReports(t)
	var rows, whole strings.Builder
	report.Print(&rows)
	effect.Print(&whole)
	known := regexp.MustCompile(`\b1 of (the )?3\b`)
	for name, text := range map[string]string{"report": rows.String(), "effectiveness": whole.String()} {
		if !known.MatchString(text) {
			t.Errorf("%s does not say the split is known for 1 of 3 calls:\n%s", name, text)
		}
	}
}

// Validates: Requirements 2.7
//
// A repeated success says nothing about how the earlier call ended.
func TestBugRepeatedSuccessLabelDoesNotClaimEarlierSuccess(t *testing.T) {
	var total Totals
	total.Add(Event{Repeat: true})
	var out strings.Builder
	Report{Period: "all", Rows: []Row{{Label: "all", Totals: total}}}.Print(&out)
	if strings.Contains(out.String(), "earlier identical call succeeded") {
		t.Fatalf("label claims an earlier success:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "earlier outcome may differ") {
		t.Fatalf("label does not say the earlier outcome may differ:\n%s", out.String())
	}
}
