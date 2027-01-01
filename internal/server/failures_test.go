package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

func TestFailureKind(t *testing.T) {
	exit := exec.Command("sh", "-c", "exit 3").Run()
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{badArguments(errors.New("x")), analytics.KindArguments},
		{opDisabled("shell"), analytics.KindArguments},
		{fmt.Errorf("wrap: %w", context.DeadlineExceeded), analytics.KindTimeout},
		{context.Canceled, analytics.KindCanceled},
		{exit, analytics.KindCommand},
		{fmt.Errorf("read: %w", inspect.ErrBudget), analytics.KindBudget},
		{condense.ErrLosslessCeiling, analytics.KindBudget},
		{&fs.PathError{Op: "stat", Path: "p", Err: fs.ErrNotExist}, analytics.KindNotFound},
		{fs.ErrPermission, analytics.KindDenied},
		{errors.New("anything else"), analytics.KindTool},
	} {
		if got := failureKind(c.err); got != c.want {
			t.Errorf("%v: got %q, want %q", c.err, got, c.want)
		}
	}
	if exit == nil {
		t.Fatal("sh exit 3 succeeded")
	}
}

func TestFailureKindOutsideRoot(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	_, err = root.Stat("../outside")
	if err == nil || failureKind(err) != analytics.KindDenied {
		t.Fatalf("%v -> %q", err, failureKind(err))
	}
}

func TestCallLogRepeat(t *testing.T) {
	l := newCallLog()
	first := l.begin("condense", json.RawMessage(`{"op":"read","path":"a"}`))
	if first.seen || first.failed {
		t.Fatal("first call counted as a repeat")
	}
	l.end(first, "condensed_read", false, "")
	if tok := l.begin("condense", json.RawMessage(`{ "path": "a", "op": "read" }`)); !tok.seen || tok.failed {
		t.Fatal("reordered arguments not recognized")
	}
	if l.begin("condense", json.RawMessage(`{"op":"read","path":"b"}`)).seen || l.begin("other", json.RawMessage(`{"op":"read","path":"a"}`)).seen {
		t.Fatal("different call counted as a repeat")
	}
	if tok := (*callLog)(nil).begin("condense", nil); tok.seen || tok.failed {
		t.Fatal("nil log")
	}
	for i := range maxLoggedCalls + 10 {
		l.begin("condense", json.RawMessage(fmt.Sprintf(`{"i":%d}`, i)))
	}
	if len(l.seen) != maxLoggedCalls {
		t.Fatal(len(l.seen))
	}
}

// TestMCPFailureAnalytics drives real calls through the server and checks
// that every failure is counted with a category, retries are marked, and no
// message text or path reaches the analytics store.
func TestMCPFailureAnalytics(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("secret-line\n", 500)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ok.txt"), []byte("fine\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, InspectTools: true, Focus: true, Store: cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute}, Limits: condense.Limits{Chars: 400, Lines: 40}}
	ctx := context.Background()
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	call := func(args map[string]any, wantErr bool) {
		t.Helper()
		res, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil || res.IsError != wantErr {
			t.Fatalf("%v: %v %v", args, res, err)
		}
	}
	call(map[string]any{"op": "read", "path": "missing.txt"}, true)
	call(map[string]any{"op": "read", "path": "missing.txt"}, true)           // a retry
	call(map[string]any{"op": "read", "path": "big.txt"}, true)               // over budget
	call(map[string]any{"op": "shell", "command": "ls"}, true)                // not in the focus schema
	call(map[string]any{"op": "read", "path": "ok.txt", "cache": true}, true) // refused by focus
	call(map[string]any{"op": "read", "path": "../escape"}, true)
	call(map[string]any{"op": "read", "path": "ok.txt"}, false)
	dir, _ := analytics.Directory()
	r, err := (analytics.Query{Period: "all", By: "error"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, row := range r.Rows[1:] {
		got[row.Label] = row.Calls
	}
	want := map[string]int64{"not-found": 2, "budget": 1, "arguments": 2, "denied": 1, "ok": 1}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("by error %v, want %v", got, want)
	}
	if total := r.Rows[0]; total.Calls != 7 || total.Errors != 6 || total.Repeats != 1 {
		t.Fatalf("%+v", total)
	}
	var out strings.Builder
	r.Print(&out)
	if !strings.Contains(out.String(), "Repeated calls (same tool and arguments in one MCP session): all 1") {
		t.Fatal(out.String())
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"missing", "big.txt", "escape", "secret", root, "budget;", "not enabled"} {
			if strings.Contains(string(data), leak) {
				t.Fatalf("analytics holds %q:\n%s", leak, data)
			}
		}
	}
}

// kinds returns the failure category of every recorded event for root.
func kinds(t *testing.T, root string) []string {
	t.Helper()
	dir, _ := analytics.Directory()
	var got []string
	id, _ := analytics.ProjectID(root)
	_, err := analytics.ReadDays(dir, func(time.Time) func(analytics.Event) {
		return func(e analytics.Event) {
			if e.Project == id {
				got = append(got, e.Tool+":"+e.Kind)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func analyticsHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
}

func TestFailureKindBatchBudget(t *testing.T) {
	// batch.go has no sentinel; this pins the text failureKind matches.
	src, err := os.ReadFile("batch.go")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), `errors.New("`+batchBudget); n != 2 {
		t.Fatalf("%d batch budget messages", n)
	}
	for _, err := range []error{errors.New(batchBudget), errors.New(batchBudget + ", request fewer files"), errBriefBudget} {
		if got := failureKind(err); got != analytics.KindBudget {
			t.Errorf("%v: %q", err, got)
		}
	}
}

// TestShellFailureKinds covers the analyzed, truncated and generic paths:
// a failing or timed-out command is a command or timeout failure there.
func TestShellFailureKinds(t *testing.T) {
	analyticsHome(t)
	root, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	shim := func(name, body string) {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	shim("eslint", `echo "$PWD/a.js"; echo "  1:1  error  Unexpected var  no-var"; echo; echo "1 problem"; exit 1`)
	c := Config{Root: root, Shell: true, Timeout: 30 * time.Second, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	call := func(args map[string]any) {
		t.Helper()
		if _, failed := callShellTool(t, c, args); !failed {
			t.Fatalf("%v succeeded", args)
		}
	}
	call(map[string]any{"command": "eslint", "args": []string{"."}})
	call(map[string]any{"command": "sh", "args": []string{"-c", "head -c 12000000 /dev/zero | tr '\\0' 'x'; exit 3"}})
	call(map[string]any{"command": "sh", "args": []string{"-c", "exit 3"}})
	call(map[string]any{"command": "sleep", "args": []string{"5"}, "timeout": 1})
	want := "condensed_shell:command condensed_shell:command condensed_shell:command condensed_shell:timeout"
	if got := strings.Join(kinds(t, root), " "); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestQueuedCallCanceled(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	c := Config{Root: root, Shell: true, InspectTools: true, Timeout: 30 * time.Second, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	ctx := t.Context()
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	done := make(chan struct{})
	for range 4 { // hold every slot
		go func() {
			cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "shell", "command": "sleep", "args": []string{"2"}}})
			done <- struct{}{}
		}()
	}
	time.Sleep(300 * time.Millisecond)
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	cl.CallTool(short, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "read", "path": "."}})
	for range 4 {
		<-done
	}
	time.Sleep(100 * time.Millisecond) // the server records the canceled call after the client gives up
	var read []string
	for _, k := range kinds(t, root) {
		if strings.HasPrefix(k, "condensed_read:") {
			read = append(read, k)
		}
	}
	if fmt.Sprint(read) != "[condensed_read:canceled]" {
		t.Fatal(kinds(t, root))
	}
}

func TestArgumentKinds(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte("x\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, Shell: true, InspectTools: true, NoCache: true, Timeout: 30 * time.Second, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	for _, args := range []map[string]any{
		{"command": "true", "timeout": 0},
		{"command": "true", "max_chars": -1},
	} {
		callShellTool(t, c, args)
	}
	ctx := t.Context()
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	for _, args := range []map[string]any{
		{"op": "read", "path": "f.txt", "context": 2},
		{"op": "read", "path": "f.txt", "cache": true},
		{"op": "json", "path": "f.txt", "pointer": "/a", "args": []string{"b"}},
	} {
		if r, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args}); err != nil || !r.IsError {
			t.Fatal(args, r, err)
		}
	}
	for _, k := range kinds(t, root) {
		if !strings.HasSuffix(k, ":arguments") {
			t.Fatal(kinds(t, root))
		}
	}
	if n := len(kinds(t, root)); n != 5 {
		t.Fatal(kinds(t, root))
	}
}

func TestFocusAnalyticsOpRecorded(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	for _, focus := range []bool{true, false} {
		c := Config{Root: root, InspectTools: true, Focus: focus, Limits: condense.Limits{Chars: 8000, Lines: 200}}
		ctx := t.Context()
		a, b := mcp.NewInMemoryTransports()
		s, err := c.Server().Connect(ctx, a, nil)
		if err != nil {
			t.Fatal(err)
		}
		cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
		if err != nil {
			t.Fatal(err)
		}
		r, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "analytics"}})
		if err != nil || r.IsError != focus {
			t.Fatal(focus, r, err)
		}
		cl.Close()
		s.Close()
	}
	// Only the refused focus call is recorded; a report is not usage.
	if got := fmt.Sprint(kinds(t, root)); got != "[invalid:arguments]" {
		t.Fatal(got)
	}
}
