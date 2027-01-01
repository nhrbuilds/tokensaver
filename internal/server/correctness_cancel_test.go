package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// correctnessSession connects one in-memory MCP client to one server.
func correctnessSession(t *testing.T, c Config) *mcp.ClientSession {
	t.Helper()
	ctx := t.Context()
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "correctness", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	return cl
}

// correctnessCall reports the reply text, the tool error flag and any protocol error.
func correctnessCall(ctx context.Context, cl *mcp.ClientSession, args map[string]any) (string, bool, error) {
	r, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
	if err != nil {
		return "", false, err
	}
	var text string
	if len(r.Content) > 0 {
		if tc, ok := r.Content[0].(*mcp.TextContent); ok {
			text = tc.Text
		}
	}
	return text, r.IsError, nil
}

func correctnessConfig(t *testing.T, root string) Config {
	t.Helper()
	return Config{
		Root:         root,
		InspectTools: true,
		Shell:        true,
		Timeout:      10 * time.Second,
		Store:        cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute},
		Limits:       condense.Limits{Chars: 8000, Lines: 200},
	}
}

func TestCorrectnessCancellationBeforeCall(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "alpha\nneedle\n"})
	cl := correctnessSession(t, correctnessConfig(t, root))
	for _, args := range []map[string]any{
		{"op": "read", "path": "a.txt"},
		{"op": "read", "path": "a.txt", "cache": true},
		{"op": "select", "path": "a.txt", "match": "needle"},
		{"op": "shell", "command": "sh", "args": []string{"-c", "echo SHOULD-NOT-RUN"}},
		{"op": "analytics"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		text, failed, err := correctnessCall(ctx, cl, args)
		if elapsed := time.Since(start); elapsed > 3*time.Second*time.Duration(raceFactor) {
			t.Errorf("%v returned after %v with a cancelled context", args["op"], elapsed)
		}
		if err == nil && !failed {
			t.Fatalf("%v succeeded with a cancelled context: %q", args["op"], text)
		}
		if strings.Contains(text, "SHOULD-NOT-RUN") {
			t.Fatalf("%v executed a command after cancellation: %q", args["op"], text)
		}
		out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt"})
		if err != nil || failed || out != "alpha\nneedle\n" {
			t.Fatalf("server unusable after cancelling %v: %q %v %v", args["op"], out, failed, err)
		}
	}
}

func TestCorrectnessCondenseHonorsCancelledContext(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "alpha\nneedle\n"})
	c := correctnessConfig(t, root)
	for _, in := range []CondenseInput{
		{Op: "read", Path: "a.txt"},
		{Op: "read", Path: "a.txt", Cache: true},
		{Op: "select", Path: "a.txt", Match: "needle"},
		{Op: "shell", Command: "sh", Args: []string{"-c", "echo SHOULD-NOT-RUN"}},
		{Op: "analytics"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		start := time.Now()
		res, _, err := c.condense(ctx, in)
		if elapsed := time.Since(start); elapsed > 3*time.Second*time.Duration(raceFactor) {
			t.Errorf("op %q returned after %v", in.Op, elapsed)
		}
		if err == nil && (res == nil || !res.IsError) {
			t.Errorf("op %q succeeded with a cancelled context: res=%+v err=%v", in.Op, res, err)
		}
		if res != nil {
			for _, part := range res.Content {
				if tc, ok := part.(*mcp.TextContent); ok && strings.Contains(tc.Text, "SHOULD-NOT-RUN") {
					t.Errorf("op %q ran after cancellation: %q", in.Op, tc.Text)
				}
			}
		}
	}
	if _, err := os.Stat(c.Store.Dir); !os.IsNotExist(err) {
		t.Errorf("a cancelled cached read created the cache directory")
	}
}

func TestCorrectnessCancellationDuringShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell cancellation uses POSIX sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"ok.txt": "ok\n"})
	cl := correctnessSession(t, correctnessConfig(t, root))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type outcome struct {
		text   string
		failed bool
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		text, failed, err := correctnessCall(ctx, cl, map[string]any{
			"op": "shell", "command": "sh", "args": []string{"-c", "echo PARTIAL; sleep 30"},
		})
		done <- outcome{text, failed, err}
	}()
	time.Sleep(250 * time.Millisecond)
	cancelled := time.Now()
	cancel()
	var got outcome
	select {
	case got = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled shell call hung")
	}
	if elapsed := time.Since(cancelled); elapsed > 5*time.Second*time.Duration(raceFactor) {
		t.Errorf("cancelled shell call returned after %v", elapsed)
	}
	if got.err == nil && !got.failed {
		t.Fatalf("cancelled shell call reported success: %q", got.text)
	}
	if got.err == nil && !strings.Contains(got.text, "context canceled") && !strings.Contains(strings.ToLower(got.text), "kill") {
		t.Errorf("cancelled shell refusal does not say it was cancelled: %q", got.text)
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "ok.txt"})
	if err != nil || failed || out != "ok\n" {
		t.Fatalf("server unusable after cancelled shell: %q %v %v", out, failed, err)
	}
}

func TestCorrectnessCancellationWhileQueued(t *testing.T) {
	analyticsHome(t)
	if runtime.GOOS == "windows" {
		t.Skip("shell slots use POSIX sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh available")
	}
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "alpha\nneedle\n"})
	cl := correctnessSession(t, correctnessConfig(t, root))
	hogCtx, hogCancel := context.WithCancel(context.Background())
	defer hogCancel()
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, _ = correctnessCall(hogCtx, cl, map[string]any{
				"op": "shell", "command": "sh", "args": []string{"-c", "echo started >> hogs.txt; sleep 30"},
			})
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(filepath.Join(root, "hogs.txt"))
		if strings.Count(string(data), "started") >= 4 {
			break
		}
		if time.Now().After(deadline) {
			hogCancel()
			wg.Wait()
			t.Fatal("four shell calls did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, args := range []map[string]any{
		{"op": "read", "path": "a.txt"},
		{"op": "select", "path": "a.txt", "match": "needle"},
		{"op": "analytics"},
	} {
		ctx, cancel := context.WithCancel(context.Background())
		timer := time.AfterFunc(100*time.Millisecond, cancel)
		start := time.Now()
		_, failed, err := correctnessCall(ctx, cl, args)
		timer.Stop()
		cancel()
		if elapsed := time.Since(start); elapsed > 3*time.Second*time.Duration(raceFactor) {
			t.Errorf("queued %v returned after %v", args["op"], elapsed)
		}
		if err == nil && !failed {
			t.Errorf("queued %v succeeded after cancellation", args["op"])
		}
	}
	hogCancel()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("queued shell calls did not stop")
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt"})
	if err != nil || failed || out != "alpha\nneedle\n" {
		t.Fatalf("server unusable after queued cancellations: %q %v %v", out, failed, err)
	}
}
