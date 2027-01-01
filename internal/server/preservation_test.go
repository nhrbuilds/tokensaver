package server

import (
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

// Behavior the repeat note changes must keep. These tests do not depend on the
// note's full wording, only on the words every note shares.
const repeatMarker = "failed earlier in this session"

func preservationConfig(root string) Config {
	return Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
}

// Validates: Requirements 3.4, 3.6
//
// Two sessions of one server read files that appear and disappear. A success,
// and a failure with no earlier identical failure in that session, match the
// reply of a session with no history. A failure that directly follows an
// identical failure keeps that diagnostic and adds the note.
func TestPreservedRepliesAcrossInterleavedSessions(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	config := preservationConfig(root)
	ctx := context.Background()
	rng := rand.New(rand.NewPCG(3, 4))
	for round := range 20 {
		server := config.Server()
		var sessions [2]*mcp.ClientSession
		for i := range sessions {
			a, b := mcp.NewInMemoryTransports()
			if _, err := server.Connect(ctx, a, nil); err != nil {
				t.Fatal(err)
			}
			cl, err := mcp.NewClient(&mcp.Implementation{Name: "p", Version: "1"}, nil).Connect(ctx, b, nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cl.Close() })
			sessions[i] = cl
		}
		fresh := reviewClient(t, config)
		type history struct{ last, ever bool }
		var seen [2]map[string]history
		seen[0], seen[1] = map[string]history{}, map[string]history{}
		for step := range 12 {
			name := []string{"a.txt", "b.txt"}[rng.IntN(2)]
			path := filepath.Join(root, name)
			if rng.IntN(3) == 0 {
				writeFiles(t, root, map[string]string{name: "fine\n"})
			} else if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			who := rng.IntN(2)
			args := map[string]any{"op": "read", "path": name}
			res, err := sessions[who].CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
			if err != nil || res == nil || len(res.Content) == 0 {
				t.Fatalf("round %d step %d: %v %v", round, step, res, err)
			}
			got := res.Content[0].(*mcp.TextContent).Text
			// A new client has no history, so it gives the bare reply.
			bare, failed := fresh(args)
			fresh = reviewClient(t, config)
			if res.IsError != failed {
				t.Fatalf("round %d step %d: error %v, want %v", round, step, res.IsError, failed)
			}
			h := seen[who][name]
			switch {
			case !failed || !h.ever:
				if got != bare {
					t.Fatalf("round %d step %d session %d: got %q, want %q", round, step, who, got, bare)
				}
			case h.last:
				if !strings.HasPrefix(got, bare) || !strings.Contains(strings.TrimPrefix(got, bare), repeatMarker) {
					t.Fatalf("round %d step %d session %d: no note: %q", round, step, who, got)
				}
			}
			seen[who][name] = history{last: failed, ever: h.ever || failed}
		}
	}
}

// Validates: Requirements 3.5
func TestPreservedRepeatNotesWithAnalyticsDisabled(t *testing.T) {
	for _, off := range []string{"off", "false", "0"} {
		t.Run(off, func(t *testing.T) {
			analyticsHome(t)
			t.Setenv("TOKENSAVER_ANALYTICS", off)
			root := t.TempDir()
			writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
			call := reviewClient(t, preservationConfig(root))
			for range 2 {
				if got, failed := call(map[string]any{"op": "read", "path": "ok.txt"}); failed || strings.Contains(got, repeatMarker) {
					t.Fatalf("success: %v %q", failed, got)
				}
			}
			args := map[string]any{"op": "read", "path": "missing.txt"}
			first, failed := call(args)
			if !failed || strings.Contains(first, repeatMarker) {
				t.Fatalf("first failure: %q", first)
			}
			second, failed := call(args)
			if !failed || !strings.HasPrefix(second, first) || !strings.Contains(strings.TrimPrefix(second, first), repeatMarker) {
				t.Fatalf("second failure: %q", second)
			}
			dir, err := analytics.Directory()
			if err != nil {
				t.Fatal(err)
			}
			if files, err := filepath.Glob(filepath.Join(dir, "*")); err != nil || len(files) != 0 {
				t.Fatalf("recorded while disabled: %v %v", files, err)
			}
		})
	}
}
