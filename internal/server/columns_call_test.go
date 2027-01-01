package server

import (
	"encoding/json"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

// Each refused call was made in a live trial. The answer must hold a call the
// server accepts, so the next attempt works.
func TestColumnRefusalsOfferAWorkingCall(t *testing.T) {
	root := t.TempDir()
	long := `{"workers":{"preview":{"limit":212,"region":"se"},"pad":"` + strings.Repeat("x", 20000) + `"}}` + "\n"
	writeFiles(t, root, map[string]string{"config.json": long})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Focus: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	for _, args := range []map[string]any{
		{"op": "select", "path": "config.json", "match": "preview", "context": 200},
		{"op": "select", "path": "config.json", "match": "preview", "args": []string{"columns"}, "context": 128},
		{"op": "select", "path": "config.json", "match": "preview", "args": []string{"columns"}, "context": 0},
		{"op": "select", "path": "config.json", "match": "preview", "args": []string{"columns"}, "name": "columns", "context": 200},
		{"op": "select", "path": "config.json", "args": []string{"preview", "200"}, "name": "columns"},
		{"op": "select", "path": "config.json", "args": []string{"preview"}, "name": "columns", "context": 0},
		{"op": "select", "path": "config.json", "args": []string{"columns", "preview"}, "context": 200},
	} {
		got, failed := call(args)
		start := strings.Index(got, `{"op":"select"`)
		if !failed || start < 0 {
			t.Errorf("%v: no call offered: %q", args, got)
			continue
		}
		var next map[string]any
		if err := json.NewDecoder(strings.NewReader(got[start:])).Decode(&next); err != nil {
			t.Fatal(err)
		}
		if out, failed := call(next); failed || !strings.Contains(out, "preview") {
			t.Errorf("%v: offered %v, which answered %q", args, next, out)
		}
	}
}

// A call is offered only where it can work. A read context above 20 counts
// lines, so no columns call keeps it.
func TestNoColumnCallWhereItCannotWork(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"dir/a.txt": "x\n", "big.txt": strings.Repeat("x\n", 1<<20+1), "a.txt": "x\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	for _, args := range []map[string]any{
		{"op": "read", "path": "a.txt", "match": "x", "context": 64},
		{"op": "read", "path": "dir", "match": "x", "context": 64},
		{"op": "read", "path": "big.txt", "match": "x", "context": 64},
		{"op": "read", "path": "gone", "match": "x", "context": 64},
		{"op": "select", "path": "a.txt", "start_line": 1, "end_line": 1, "context": 64},
		{"op": "select", "path": "dir", "match": "x", "context": 64},
	} {
		if got, failed := call(args); !failed || strings.Contains(got, `{"op":"select"`) {
			t.Errorf("%v: %q", args, got)
		}
	}
}
