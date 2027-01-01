package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"tokensaver/internal/analytics"
	"tokensaver/internal/registry"
)

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

// httpClient serves srv through the stateless endpoint and connects an SDK
// client to it.
func httpClient(t *testing.T, root string, srv *mcp.Server) *mcp.ClientSession {
	t.Helper()
	ts := httptest.NewUnstartedServer(nil)
	e := registry.Endpoint{Root: root, Address: ts.Listener.Addr().String(), Token: "test-token"}
	ts.Config.Handler = Handler(e, srv)
	ts.Start()
	t.Cleanup(ts.Close)
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "http", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: ts.URL + "/mcp", HTTPClient: &http.Client{Transport: bearer(e.Token)}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	return cl
}

// Stateless requests have no session identity, so one server keeps one
// history for them. Clients of that server therefore share it.
func TestStatelessHTTPKeepsRepeatHistory(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	srv := preservationConfig(root).Server()
	one, two := httpClient(t, root, srv), httpClient(t, root, srv)

	if got := readMissing(t, one); strings.Contains(got, repeatMarker) {
		t.Fatalf("first failure has a note: %q", got)
	}
	for i, cl := range []*mcp.ClientSession{one, two} {
		if got := readMissing(t, cl); !strings.Contains(got, repeatSameCategoryNote) {
			t.Fatalf("repeat %d has no note: %q", i+1, got)
		}
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	report, err := (analytics.Query{Period: "all"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := report.Rows[0]; got.Calls != 3 || got.TelemetryCalls != 3 || got.Repeats != 2 || got.RepeatedFailed != 2 {
		t.Fatalf("totals: %+v", got)
	}
}

// The temporary session of each stateless request must not be retained.
func TestStatelessHTTPDoesNotRetainSessions(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	logs := newSessionLogs()
	srv := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "1"}, nil)
	mcp.AddTool(srv, &mcp.Tool{Name: "condense"}, func(context.Context, *mcp.CallToolRequest, map[string]any) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{}, nil, nil
	})
	srv.AddReceivingMiddleware(preservationConfig(root).measure(logs))
	cl := httpClient(t, root, srv)
	for range 3 {
		if _, err := cl.CallTool(context.Background(), &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "read"}}); err != nil {
			t.Fatal(err)
		}
	}
	if len(logs.logs) != 1 {
		t.Fatalf("histories: %d, want 1", len(logs.logs))
	}
	for key := range logs.logs {
		if _, ok := key.(mcp.Session); ok {
			t.Fatalf("history keyed by a session object: %T", key)
		}
	}
}

func TestSessionHistoryEvictsLeastRecentlyUsed(t *testing.T) {
	logs := newSessionLogs()
	first, second := logs.forKey(0), logs.forKey(1)
	for i := 2; i < maxLoggedSessions; i++ {
		logs.forKey(i)
	}
	logs.forKey(0) // 1 is now the least recently used
	logs.forKey(maxLoggedSessions)
	if logs.forKey(0) != first {
		t.Fatal("recently used history was evicted")
	}
	if logs.forKey(1) == second {
		t.Fatal("least recently used history was kept")
	}
}

// Direct tray calls carry no session ID and get a new server per request, so
// their history has to live in the tray, one per project.
func TestTrayDirectCallsKeepRepeatHistoryPerProject(t *testing.T) {
	analyticsHome(t)
	r, err := registry.ProjectRegistry(9500)
	if err != nil {
		t.Fatal(err)
	}
	h := TrayHandler(r)
	read := func(e registry.Endpoint) string {
		req := httptest.NewRequest("POST", e.URL(), strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"condense","arguments":{"op":"read","path":"missing.txt"}}}`))
		req.Header.Set("Authorization", "Bearer "+e.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Body.String()
	}
	for _, root := range []string{t.TempDir(), t.TempDir()} {
		e, err := r.Add(root)
		if err != nil {
			t.Fatal(err)
		}
		if got := read(e); strings.Contains(got, repeatMarker) {
			t.Fatalf("first failure has a note: %q", got)
		}
		if got := read(e); !strings.Contains(got, repeatSameCategoryNote) {
			t.Fatalf("repeat has no note: %q", got)
		}
		dir, err := analytics.Directory()
		if err != nil {
			t.Fatal(err)
		}
		report, err := (analytics.Query{Period: "all"}).Report(dir, e.Root, time.Now(), 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := report.Rows[0]; got.TelemetryCalls != 2 || got.Repeats != 1 || got.RepeatedFailed != 1 {
			t.Fatalf("totals: %+v", got)
		}
	}
}
