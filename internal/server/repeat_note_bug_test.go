package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

// Bug conditions for the repeat note and the telemetry version marker. Each
// test states the required behavior, so it fails while the defect exists.

// Validates: Requirements 2.3
//
// A missing file that is then created as binary fails for a new cause. The
// reply must keep the current diagnostic and claim nothing about the cause
// being unchanged.
func TestBugRepeatNoteAfterMissingThenBinary(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	config := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	call := reviewClient(t, config)
	args := map[string]any{"op": "read", "path": "data.bin"}

	missing, failed := call(args)
	if !failed {
		t.Fatalf("missing read succeeded: %q", missing)
	}
	if err := os.WriteFile(filepath.Join(root, "data.bin"), []byte{0, 1, 2, 0, 255, 0}, 0o600); err != nil {
		t.Fatal(err)
	}
	repeated, failed := call(args)
	if !failed {
		t.Fatalf("binary read succeeded: %q", repeated)
	}
	// A new session has no history, so its reply is the bare diagnostic.
	current, failed := reviewClient(t, config)(args)
	if !failed || current == missing {
		t.Fatalf("the two causes must differ: %q then %q", missing, current)
	}
	if !strings.HasPrefix(repeated, current) {
		t.Fatalf("current diagnostic is incomplete:\n got %q\nwant prefix %q", repeated, current)
	}
	note := strings.TrimPrefix(repeated, current)
	for _, claim := range []string{"unchanged", "change the arguments"} {
		if strings.Contains(note, claim) {
			t.Errorf("repeat note after a different cause says %q: %q", claim, note)
		}
	}
}

// Validates: Requirements 2.3
//
// Changing arguments is advised only for two argument or two budget failures.
// A file that is missing twice is neither.
func TestBugRepeatedNotFoundDoesNotAdviseChangingArguments(t *testing.T) {
	analyticsHome(t)
	call := reviewClient(t, Config{Root: t.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	args := map[string]any{"op": "read", "path": "missing.txt"}
	first, failed := call(args)
	if !failed {
		t.Fatalf("missing read succeeded: %q", first)
	}
	second, failed := call(args)
	if !failed || !strings.HasPrefix(second, first) {
		t.Fatalf("current diagnostic is incomplete: %q", second)
	}
	if note := strings.TrimPrefix(second, first); strings.Contains(note, "change the arguments") {
		t.Fatalf("not-found repeat advised changing arguments: %q", note)
	}
}

// Validates: Requirements 2.5
//
// Recorded events state the telemetry contract version.
func TestBugRecordedEventsCarryContractVersion(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt"}); failed {
		t.Fatalf("read failed: %q", got)
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil || len(files) != 1 {
		t.Fatalf("event files: %v %v", files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &event); err != nil {
		t.Fatal(err)
	}
	if event["v"] != float64(2) {
		t.Fatalf("event has no contract version 2: %s", data)
	}
}
