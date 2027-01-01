package analytics

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Stored and printed JSON forms that the telemetry changes must keep. Fields
// may be added; these names and types may not change.

func requireJSON(t *testing.T, value any, want map[string]string) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for name, kind := range want {
		v, ok := got[name]
		if have := fmt.Sprintf("%T", v); !ok || have != kind {
			t.Errorf("%T field %q: present %v, type %s, want %s", value, name, ok, have, kind)
		}
	}
}

func fields(kind string, names ...string) map[string]string {
	out := map[string]string{}
	for _, name := range names {
		out[name] = kind
	}
	return out
}

func merged(parts ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, part := range parts {
		for k, v := range part {
			out[k] = v
		}
	}
	return out
}

// Validates: Requirements 3.7
func TestPreservedJSONFields(t *testing.T) {
	requireJSON(t, Event{
		Project: "p", Tool: "t", Original: 1, Returned: 1, Comparable: true, SavedCalls: 1,
		Cache: "hit", Filter: "f", Failed: true, Kind: KindTool, Repeat: true,
		RepeatFailed: true, Recovered: true, Micros: 1,
	}, merged(
		fields("string", "p", "t", "c", "f", "k"),
		fields("float64", "i", "o", "s", "us"),
		fields("bool", "b", "e", "r", "rf", "rc"),
	))
	requireJSON(t, Row{Label: "all"}, merged(
		fields("string", "label"),
		fields("float64", "calls", "estimated_calls_saved", "errors", "repeated_calls",
			"repeated_successful_calls", "repeated_failed_calls", "recovered_calls",
			"cache_hits", "cache_misses", "compared_calls", "original_bytes",
			"returned_bytes", "estimated_tokens_saved", "reduction_percent", "duration_us"),
	))
	requireJSON(t, Report{By: "tool", Rows: []Row{{}}, Skipped: 1, Truncated: true}, merged(
		fields("string", "scope", "date", "period", "by"),
		map[string]string{"rows": "[]interface {}", "skipped_records": "float64", "truncated": "bool"},
	))
	requireJSON(t, Effectiveness{Skipped: 1}, merged(
		fields("string", "scope", "date", "period", "label", "whole_session_savings"),
		fields("float64", "tool_calls", "comparable_calls", "successful_calls", "failed_calls",
			"repeated_calls", "repeated_successful_calls", "repeated_failed_calls",
			"recovered_calls", "estimated_original_tokens", "estimated_returned_tokens",
			"estimated_saved_tokens", "output_reduction_percent", "calls_positive_savings",
			"calls_positive_percent", "calls_saved_90_plus", "calls_saved_90_plus_percent",
			"calls_negative_savings", "calls_negative_percent", "skipped_records"),
	))
}

// Validates: Requirements 3.3, 3.7
//
// Records stored before the newer fields existed are still counted.
func TestPreservedReadingOfOlderRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "analytics")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	records := `{"p":"0123456789abcdef","t":"condensed_read","i":400,"o":40,"b":true}
{"p":"0123456789abcdef","t":"brief","e":true}
{"p":"0123456789abcdef","t":"condensed_read","e":true,"k":"not-found","r":true}
`
	if err := os.WriteFile(filepath.Join(dir, day.Format(time.DateOnly)+".jsonl"), []byte(records), 0o600); err != nil {
		t.Fatal(err)
	}
	q := Query{Period: "all", Global: true}
	report, err := q.Report(dir, "", day, 0)
	if err != nil {
		t.Fatal(err)
	}
	total := report.Rows[0]
	if report.Skipped != 0 || total.Calls != 3 || total.Errors != 2 || total.Repeats != 1 ||
		total.RepeatedFailed != 0 || total.Recovered != 0 || total.Tokens != 90 {
		t.Fatalf("report: skipped %d, %+v", report.Skipped, total)
	}
	effect, err := q.Effectiveness(dir, "", day)
	if err != nil {
		t.Fatal(err)
	}
	if effect.Skipped != 0 || effect.Calls != 3 || effect.Failed != 2 || effect.Repeated != 1 || effect.Saved != 90 {
		t.Fatalf("effectiveness: %+v", effect)
	}
}
