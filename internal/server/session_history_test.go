package server

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// historyClient connects a new client to srv over in-memory transports.
func historyClient(t *testing.T, srv *mcp.Server) (*mcp.ClientSession, *mcp.ServerSession) {
	t.Helper()
	ctx := context.Background()
	a, b := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "h", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	return cl, ss
}

func closeHistoryClient(cl *mcp.ClientSession, ss *mcp.ServerSession) {
	_ = cl.Close()
	_ = ss.Wait()
}

func readMissing(t *testing.T, cl *mcp.ClientSession) string {
	t.Helper()
	res, err := cl.CallTool(context.Background(), &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "read", "path": "missing.txt"}})
	if err != nil {
		t.Error(err)
		return ""
	}
	if !res.IsError {
		t.Error("missing read succeeded")
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// Validates: Requirements 3.6
//
// Sessions without an ID must not inherit the history of a closed session,
// even when the runtime gives a new session the old one's address.
func TestNewSessionNeverInheritsClosedSessionHistory(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	srv := preservationConfig(root).Server()
	seen := map[string]bool{}
	reused, leaked := 0, 0
	const rounds = 400
	for range rounds {
		cl, ss := historyClient(t, srv)
		if ss.ID() != "" {
			t.Fatalf("in-memory session has an ID %q; this test needs sessions without one", ss.ID())
		}
		address := fmt.Sprintf("%p", ss)
		if seen[address] {
			reused++
		}
		seen[address] = true
		if strings.Contains(readMissing(t, cl), repeatMarker) {
			leaked++
		}
		closeHistoryClient(cl, ss)
		runtime.GC()
	}
	t.Logf("%d of %d sessions reused an address", reused, rounds)
	if leaked != 0 {
		t.Fatalf("%d of %d new sessions inherited history (%d reused an address)", leaked, rounds, reused)
	}
}

// Validates: Requirements 3.6
//
// Only maxLoggedSessions histories are kept; the oldest is dropped first.
func TestOldestSessionHistoryIsEvicted(t *testing.T) {
	analyticsHome(t)
	srv := preservationConfig(t.TempDir()).Server()
	clients := make([]*mcp.ClientSession, maxLoggedSessions+1)
	for i := range clients {
		cl, ss := historyClient(t, srv)
		t.Cleanup(func() { closeHistoryClient(cl, ss) })
		clients[i] = cl
		if got := readMissing(t, cl); strings.Contains(got, repeatMarker) {
			t.Fatalf("session %d: first failure has a note: %q", i, got)
		}
	}
	// Check a kept history first: the evicted session's next call takes a
	// slot and evicts another.
	if got := readMissing(t, clients[maxLoggedSessions]); !strings.Contains(got, repeatMarker) {
		t.Fatalf("newest session lost its history: %q", got)
	}
	if got := readMissing(t, clients[0]); strings.Contains(got, repeatMarker) {
		t.Fatalf("oldest session kept its history past the bound: %q", got)
	}
}

// Validates: Requirements 3.6
func TestReconnectStartsWithEmptyHistory(t *testing.T) {
	analyticsHome(t)
	srv := preservationConfig(t.TempDir()).Server()
	cl, ss := historyClient(t, srv)
	other, otherSession := historyClient(t, srv)
	t.Cleanup(func() { closeHistoryClient(other, otherSession) })
	readMissing(t, cl)
	readMissing(t, other)
	if got := readMissing(t, cl); !strings.Contains(got, repeatMarker) {
		t.Fatalf("no note before reconnect: %q", got)
	}
	closeHistoryClient(cl, ss)
	cl, ss = historyClient(t, srv)
	t.Cleanup(func() { closeHistoryClient(cl, ss) })
	if got := readMissing(t, cl); strings.Contains(got, repeatMarker) {
		t.Fatalf("reconnected session inherited history: %q", got)
	}
	if got := readMissing(t, other); !strings.Contains(got, repeatMarker) {
		t.Fatalf("surviving session lost its history: %q", got)
	}
}

// Validates: Requirements 3.4, 3.6
//
// Identical calls that overlap may or may not see an earlier failure, but the
// diagnostic stays complete and a later call gets the note.
func TestConcurrentIdenticalFailures(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	bare, _ := reviewClient(t, preservationConfig(root))(map[string]any{"op": "read", "path": "missing.txt"})
	cl, ss := historyClient(t, preservationConfig(root).Server())
	t.Cleanup(func() { closeHistoryClient(cl, ss) })
	var wg sync.WaitGroup
	replies := make([]string, 16)
	for i := range replies {
		wg.Add(1)
		go func() {
			defer wg.Done()
			replies[i] = readMissing(t, cl)
		}()
	}
	wg.Wait()
	for _, got := range replies {
		rest, ok := strings.CutPrefix(got, bare)
		if !ok || (rest != "" && strings.TrimSpace(rest) != repeatSameCategoryNote) {
			t.Fatalf("got %q, want %q with or without the note", got, bare)
		}
	}
	if got := readMissing(t, cl); !strings.Contains(got, repeatSameCategoryNote) {
		t.Fatalf("no note after concurrent failures: %q", got)
	}
}
