package analytics

import (
	"testing"
	"time"
)

// A CLI call cannot repeat within an MCP session, so its outcome fields are
// known. A record written without a version stays unknown.
func TestRecordedCLICallsDoNotLeaveTheSplitUnknown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "")
	root := t.TempDir()
	Record(root, Event{Tool: "filter"}, time.Now())
	dir, err := Directory()
	if err != nil {
		t.Fatal(err)
	}
	check := func(calls, versioned int64) {
		t.Helper()
		r, err := (Query{Period: "all"}).Report(dir, root, time.Now(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := r.Rows[0]; got.Calls != calls || got.TelemetryCalls != versioned {
			t.Fatalf("calls %d, telemetry %d, want %d and %d", got.Calls, got.TelemetryCalls, calls, versioned)
		}
	}
	check(1, 1)
	id, err := ProjectID(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := Append(dir, time.Now(), Event{Project: id, Tool: "filter"}); err != nil {
		t.Fatal(err)
	}
	check(2, 1)
}
