package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
	"tokensaver/internal/registry"
)

// The same failing request sent twice in one session gets the original
// refusal plus a deterministic note about the repetition, with the failure
// category preserved.
func TestRepeatedFailureGetsAnExplanation(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	first, failed := call(map[string]any{"op": "read", "path": "missing.txt"})
	if !failed || strings.Contains(first, repeatMarker) {
		t.Fatalf("first refusal: %q", first)
	}
	second, failed := call(map[string]any{"op": "read", "path": "missing.txt"})
	if !failed || !strings.Contains(second, first) || !strings.Contains(second, repeatSameCategoryNote) {
		t.Fatalf("second refusal must keep the first refusal and name the repetition: %q", second)
	}
	// A repeated successful call is not an error and gets no note.
	a, failed := call(map[string]any{"op": "read", "path": "ok.txt"})
	if failed || strings.Contains(a, repeatMarker) {
		t.Fatalf("first success: %q", a)
	}
	b, failed := call(map[string]any{"op": "read", "path": "ok.txt"})
	if failed || strings.Contains(b, repeatMarker) {
		t.Fatalf("repeated success must stay unchanged: %q", b)
	}
	dir, _ := analytics.Directory()
	report, err := (analytics.Query{Period: "all", By: "error"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, row := range report.Rows[1:] {
		got[row.Label] = row.Calls
	}
	if got["not-found"] != 2 || got["ok"] != 2 {
		t.Fatalf("categories after the repeat: %v", got)
	}
	if total := report.Rows[0]; total.Errors != 2 || total.Repeats != 2 {
		t.Fatalf("totals: %+v", total)
	}
}

// A successful call after a failed call of the same operation is recorded as
// a recovery, once per failure.
func TestRecoveryAfterFailureIsRecorded(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	if _, failed := call(map[string]any{"op": "read", "path": "missing.txt"}); !failed {
		t.Fatal("expected a refusal")
	}
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt"}); failed {
		t.Fatalf("second read failed: %q", got)
	}
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt", "max_chars": 100}); failed {
		t.Fatalf("third read failed: %q", got)
	}
	dir, _ := analytics.Directory()
	report, err := (analytics.Query{Period: "all"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	total := report.Rows[0]
	if total.Calls != 3 || total.Errors != 1 || total.Recovered != 1 {
		t.Fatalf("totals: %+v", total)
	}
	var out strings.Builder
	report.Print(&out)
	if !strings.Contains(out.String(), "Observed follow-up success after a failure (a later call of the same operation succeeded; recovery is not proven): all 1") {
		t.Fatal(out.String())
	}
	// A rejected malformed call is answered by the next success (once).
	if _, failed := call(map[string]any{"op": "nonsense"}); !failed {
		t.Fatal("expected a refusal for an unknown operation")
	}
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt", "max_chars": 90}); failed {
		t.Fatalf("corrected call failed: %q", got)
	}
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt", "max_chars": 80}); failed {
		t.Fatalf("further call failed: %q", got)
	}
	report, err = (analytics.Query{Period: "all"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if total := report.Rows[0]; total.Recovered != 2 {
		t.Fatalf("a fixed malformed call must count one recovery: %+v", total)
	}
}

// A successful read followed by a missing file is a repeated request, not a
// repeated failure. It must not claim the same request already failed.
func TestSuccessThenFailureIsNotCalledPreviousFailure(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	if got, failed := call(map[string]any{"op": "read", "path": "ok.txt"}); failed {
		t.Fatalf("first read failed: %q", got)
	}
	if err := os.Remove(filepath.Join(root, "ok.txt")); err != nil {
		t.Fatal(err)
	}
	got, failed := call(map[string]any{"op": "read", "path": "ok.txt"})
	if !failed {
		t.Fatalf("removed file succeeded: %q", got)
	}
	if strings.Contains(got, repeatMarker) {
		t.Fatalf("failure after success was described as a previous failure: %q", got)
	}
	if !strings.Contains(strings.ToLower(got), "not exist") && !strings.Contains(strings.ToLower(got), "no such") && !strings.Contains(got, "not found") {
		t.Fatalf("original reason missing: %q", got)
	}
}

func TestFailureSuccessFailureDoesNotKeepStaleFailure(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"file.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	if _, failed := call(map[string]any{"op": "read", "path": "later.txt"}); !failed {
		t.Fatal("missing read succeeded")
	}
	writeFiles(t, root, map[string]string{"later.txt": "now here\n"})
	if got, failed := call(map[string]any{"op": "read", "path": "later.txt"}); failed {
		t.Fatalf("created file failed: %q", got)
	}
	if err := os.Remove(filepath.Join(root, "later.txt")); err != nil {
		t.Fatal(err)
	}
	got, failed := call(map[string]any{"op": "read", "path": "later.txt"})
	if !failed {
		t.Fatalf("removed file succeeded: %q", got)
	}
	if strings.Contains(got, repeatMarker) {
		t.Fatalf("stale failure note after a success: %q", got)
	}
}

// Two MCP sessions on the same server must not share retry history.
func TestRetryHistoryIsScopedToTheSession(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	ctx := context.Background()
	srv := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}.Server()
	connect := func() *mcp.ClientSession {
		t.Helper()
		a, b := mcp.NewInMemoryTransports()
		if _, err := srv.Connect(ctx, a, nil); err != nil {
			t.Fatal(err)
		}
		cl, err := mcp.NewClient(&mcp.Implementation{Name: "s", Version: "1"}, nil).Connect(ctx, b, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cl.Close() })
		return cl
	}
	one, two := connect(), connect()
	call := func(cl *mcp.ClientSession, args map[string]any) (string, bool) {
		t.Helper()
		res, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil || res == nil || len(res.Content) == 0 {
			t.Fatalf("%v: %v %v", args, res, err)
		}
		text, _ := res.Content[0].(*mcp.TextContent)
		return text.Text, res.IsError
	}
	first, failed := call(one, map[string]any{"op": "read", "path": "missing.txt"})
	if !failed {
		t.Fatalf("first missing read succeeded: %q", first)
	}
	other, failed := call(two, map[string]any{"op": "read", "path": "missing.txt"})
	if !failed || strings.Contains(other, repeatMarker) {
		t.Fatalf("second session inherited retry history: %q", other)
	}
	again, failed := call(one, map[string]any{"op": "read", "path": "missing.txt"})
	if !failed || !strings.Contains(again, repeatSameCategoryNote) {
		t.Fatalf("first session lost its retry history: %q", again)
	}
}

// Analytics opt-out stops recording but keeps accurate refusal behavior.
func TestAnalyticsOptOutStillExplainsRepeatedFailures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	first, failed := call(map[string]any{"op": "read", "path": "missing.txt"})
	if !failed {
		t.Fatalf("missing read succeeded: %q", first)
	}
	second, failed := call(map[string]any{"op": "read", "path": "missing.txt"})
	if !failed || !strings.Contains(second, first) || !strings.Contains(second, repeatSameCategoryNote) {
		t.Fatalf("repeat note missing with analytics off: %q", second)
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) != 0 {
		t.Fatalf("analytics wrote while disabled: %v", entries)
	}
}

func TestRepeatedTimeoutDoesNotAdviseChangingArguments(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	c := Config{Root: root, Shell: true, InspectTools: true, Timeout: 150 * time.Millisecond, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	ctx := context.Background()
	a, b := mcp.NewInMemoryTransports()
	srv, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	args := map[string]any{"op": "shell", "command": "sleep", "args": []string{"2"}}
	run := func() (string, bool) {
		res, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		text, _ := res.Content[0].(*mcp.TextContent)
		return text.Text, res.IsError
	}
	first, failed := run()
	if !failed {
		t.Fatalf("timed out command reported success: %q", first)
	}
	second, failed := run()
	if !failed || !strings.Contains(second, first) {
		t.Fatalf("second timed out call changed the reason: %q", second)
	}
	if strings.Contains(second, "change the arguments") {
		t.Fatalf("timeout repeat advised changing arguments: %q", second)
	}
	if !strings.Contains(second, repeatSameCategoryNote) {
		t.Fatalf("timeout repeat note missing: %q", second)
	}
}

func TestRepeatNoteByCategory(t *testing.T) {
	for _, c := range []struct{ earlier, current, want string }{
		{analytics.KindArguments, analytics.KindArguments, repeatFixRequestNote},
		{analytics.KindBudget, analytics.KindBudget, repeatFixRequestNote},
		{analytics.KindNotFound, analytics.KindNotFound, repeatSameCategoryNote},
		{analytics.KindTimeout, analytics.KindTimeout, repeatSameCategoryNote},
		{analytics.KindTool, analytics.KindTool, repeatSameCategoryNote},
		{analytics.KindArguments, analytics.KindBudget, repeatOtherCategoryNote},
		{analytics.KindNotFound, analytics.KindTool, repeatOtherCategoryNote},
		{analytics.KindTimeout, analytics.KindCommand, repeatOtherCategoryNote},
	} {
		if got := repeatNoteFor(c.earlier, c.current); got != c.want {
			t.Errorf("%s then %s: %q", c.earlier, c.current, got)
		}
	}
}

func TestCallLogStoresNoArgumentsOrContent(t *testing.T) {
	l := newCallLog()
	secret := "secret-path-and-content-9f3a"
	args := json.RawMessage(fmt.Sprintf(`{"op":"read","path":%q}`, secret))
	tok := l.begin("condense", args)
	l.end(tok, "condensed_read", true, analytics.KindNotFound)
	logs := newSessionLogs()
	logs.forKey("session")
	logs.forKey("session").end(logs.forKey("session").begin("condense", args), "condensed_read", true, analytics.KindNotFound)
	for _, dump := range []string{fmt.Sprintf("%+v", l), fmt.Sprintf("%+v", logs)} {
		if strings.Contains(dump, secret) {
			t.Fatalf("call history retained the raw argument: %s", dump)
		}
	}
}

func TestCallLogSeparatesOutcomesAndBoundsMemory(t *testing.T) {
	l := newCallLog()
	args := json.RawMessage(`{"op":"read","path":"missing"}`)
	first := l.begin("condense", args)
	if first.seen || first.failed {
		t.Fatalf("fresh call: %+v", first)
	}
	l.end(first, "condensed_read", true, analytics.KindNotFound)
	second := l.begin("condense", args)
	if !second.seen || !second.failed || second.kind != analytics.KindNotFound {
		t.Fatalf("repeated call: %+v", second)
	}
	l.end(second, "condensed_read", false, "")
	third := l.begin("condense", args)
	if !third.seen || third.failed {
		t.Fatalf("success must clear previous failure: %+v", third)
	}
	l.end(third, "condensed_read", false, "")
	for i := range maxLoggedCalls + 10 {
		l.begin("condense", json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)))
	}
	if len(l.seen) != maxLoggedCalls {
		t.Fatalf("seen states not bounded: %d", len(l.seen))
	}
	logs := newSessionLogs()
	for i := range maxLoggedSessions + 5 {
		logs.forKey(fmt.Sprintf("session-%d", i))
	}
	if len(logs.logs) != maxLoggedSessions {
		t.Fatalf("session histories not bounded: %d", len(logs.logs))
	}
	if sessions := logs.forSession(nil); sessions == nil || logs.forSession(nil) != sessions {
		t.Fatal("nil session history not stable")
	}
}

// Shared tray connections route to one server per project but keep retry
// history per MCP session.
func TestTrayConnectionsKeepSeparateRetryHistory(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "fine\n"})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	r, err := registry.ProjectRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	e, err := r.Add(root)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: TrayHandler(r), ReadHeaderTimeout: time.Second}
	go srv.Serve(ln)
	t.Cleanup(func() { _ = srv.Close() })
	ctx := context.Background()
	connect := func() *mcp.ClientSession {
		t.Helper()
		transport := &mcp.StreamableClientTransport{
			Endpoint:             e.URL(),
			DisableStandaloneSSE: true,
			HTTPClient:           &http.Client{Transport: bearerRoundTripper{token: e.Token, next: http.DefaultTransport}},
		}
		cl, err := mcp.NewClient(&mcp.Implementation{Name: "tray-test", Version: "1"}, nil).Connect(ctx, transport, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cl.Close() })
		return cl
	}
	one, two := connect(), connect()
	call := func(cl *mcp.ClientSession) (string, bool) {
		t.Helper()
		res, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "read", "path": "missing.txt"}})
		if err != nil || res == nil || len(res.Content) == 0 {
			t.Fatalf("read: %v %v", res, err)
		}
		text, _ := res.Content[0].(*mcp.TextContent)
		return text.Text, res.IsError
	}
	first, failed := call(one)
	if !failed {
		t.Fatalf("missing read succeeded: %q", first)
	}
	other, failed := call(two)
	if !failed || strings.Contains(other, repeatMarker) {
		t.Fatalf("second tray connection inherited retry history: %q", other)
	}
	again, failed := call(one)
	if !failed || !strings.Contains(again, repeatSameCategoryNote) {
		t.Fatalf("first tray connection lost retry history: %q", again)
	}
}

type bearerRoundTripper struct {
	token string
	next  http.RoundTripper
}

func (b bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(clone)
}

func TestCallLogRecovery(t *testing.T) {
	l := newCallLog()
	if l.recover("condensed_read") {
		t.Fatal("no failure recorded yet")
	}
	l.fail("condensed_read")
	if !l.recover("condensed_read") || l.recover("condensed_read") {
		t.Fatal("a failure is recovered once")
	}
	l.fail("invalid")
	if !l.recover("select") || l.recover("select") {
		t.Fatal("a corrected malformed call is recovered once")
	}
	for i := 0; i < maxFailedOps+10; i++ {
		l.fail(fmt.Sprintf("op%d", i))
	}
	if len(l.failed) != maxFailedOps {
		t.Fatalf("failed state not bounded: %d", len(l.failed))
	}
	var nilLog *callLog
	nilLog.fail("x")
	if nilLog.recover("x") {
		t.Fatal("nil log")
	}
}
