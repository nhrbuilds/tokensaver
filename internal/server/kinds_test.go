package server

import (
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

func checkKind(t *testing.T, call func(map[string]any) (string, bool), root string, args map[string]any, want string) {
	t.Helper()
	before := len(kinds(t, root))
	if got, failed := call(args); !failed {
		t.Fatalf("%v succeeded: %q", args, got)
	}
	got := kinds(t, root)
	if len(got) != before+1 || !strings.HasSuffix(got[before], ":"+want) {
		t.Errorf("%v: %v, want %s", args, got[before:], want)
	}
}

// The category is the reason the whole call failed, not the first file's.
func TestBatchKeepsTheCallsOwnCategory(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"big.txt": strings.Repeat("row\n", 30)})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 40}})
	checkKind(t, call, root, map[string]any{"op": "batch", "files": []map[string]any{{"path": "gone"}, {"path": "big.txt"}, {"path": "big.txt"}}}, analytics.KindBudget)
}

func TestSelectBriefAndJSONRefusals(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "x\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	for _, args := range []map[string]any{
		{"op": "select"},
		{"op": "select", "path": "a.txt"},
		{"op": "select", "path": "a.txt", "args": []string{""}},
		{"op": "except", "path": "a.txt"},
		{"op": "brief"},
		{"op": "brief", "task": strings.Repeat("q", 8193)},
		{"op": "json"},
		{"op": "pack"},
	} {
		checkKind(t, call, root, args, analytics.KindArguments)
	}
}

func TestBatchOnlyRecordsRefusedAnalytics(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	call := reviewClient(t, Config{Root: root, BatchOnly: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	checkKind(t, call, root, map[string]any{"op": "analytics"}, analytics.KindArguments)
}

// A context above the line limit means characters were meant, which needs
// name=columns. The refusal has to say so.
func TestSelectCharacterContextNamesColumns(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"config.json": `{"preview":{"limit":1}}` + "\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	args := map[string]any{"op": "select", "path": "config.json", "match": "preview", "context": 200}
	got, failed := call(args)
	if !failed || !strings.Contains(got, `{"op":"select","name":"columns","path":"config.json","match":"preview"`) {
		t.Fatal(got)
	}
	checkKind(t, call, root, args, analytics.KindArguments)
	args["name"] = "columns"
	if got, failed := call(args); failed {
		t.Fatal(got)
	}
}
