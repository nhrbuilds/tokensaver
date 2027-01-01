package server

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

func TestTools(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "project")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	c := Config{Root: root, Limits: condense.Limits{Chars: 256, Lines: 20}, Store: cache.Store{Dir: filepath.Join(dir, "cache"), TTL: time.Minute}, Timeout: time.Second, Shell: true}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	server, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	call := func(op string, args map[string]any, fail bool) string {
		t.Helper()
		if args == nil {
			args = map[string]any{}
		}
		args["op"] = op
		r, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if r.IsError != fail || len(r.Content) != 1 {
			t.Fatalf("%s %+v", op, r)
		}
		return r.Content[0].(*mcp.TextContent).Text
	}
	write := func(path, value string) {
		if err := os.WriteFile(filepath.Join(root, path), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("x", "one")
	read := map[string]any{"path": "x"}
	if got := call("read", read, false); got != "one" {
		t.Fatal(got)
	}
	if _, err := os.Stat(c.Store.Dir); !os.IsNotExist(err) {
		t.Fatal("unexpected cache")
	}
	call("read", map[string]any{"path": "x", "cache": true}, false)
	write("x", "second")
	if got := call("read", map[string]any{"path": "x", "cache": true}, false); got != "second" {
		t.Fatal(got)
	}
	if got := call("read", map[string]any{"path": "."}, false); got != "x" {
		t.Fatal(got)
	}
	write("settings", strings.Repeat("skip\n", 433)+"invoice_region = cobalt-west-7\n"+strings.Repeat("skip\n", 463))
	for _, query := range []struct{ match, want string }{{"invoice_region", "434: invoice_region = cobalt-west-7"}, {"nonexistent", "No matching lines"}, {"invoice_region", "434: invoice_region = cobalt-west-7"}} {
		if got := call("read", map[string]any{"path": "settings", "match": query.match, "cache": true}, false); got != query.want {
			t.Fatal(got)
		}
	}
	call("read", map[string]any{"path": "settings", "match": "a\nb"}, true)
	write("../outside", "private")
	call("read", map[string]any{"path": "../outside", "cache": true}, true)
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.Symlink("../outside", filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	call("read", map[string]any{"path": "link"}, true)
	shell := func(script string) map[string]any {
		return map[string]any{"command": "sh", "args": []string{"-c", script}}
	}
	if got := call("shell", shell("echo out; echo err >&2; exit 7"), true); !strings.Contains(got, "out\nerr") || !strings.Contains(got, "exit status 7") {
		t.Fatal(got)
	}
	// A cache request on the shell op is ignored: command output depends
	// on state the cache key cannot see, so it always runs fresh.
	call("shell", map[string]any{"command": "sh", "args": []string{"-c", "cat x"}, "cache": true}, false)
	write("x", "third")
	if got := call("shell", map[string]any{"command": "sh", "args": []string{"-c", "cat x"}, "cache": true}, false); got != "third" {
		t.Fatal(got)
	}
	if got := call("shell", shell("sleep 10"), true); !strings.Contains(got, "deadline") {
		t.Fatal(got)
	}
	// A per-call timeout overrides the one-second server default in both
	// directions: more room when the command needs it, less when it hangs.
	call("shell", map[string]any{"command": "sh", "args": []string{"-c", "sleep 1.5"}, "timeout": 3}, false)
	if got := call("shell", map[string]any{"command": "sh", "args": []string{"-c", "sleep 3"}, "timeout": 1}, true); !strings.Contains(got, "deadline") {
		t.Fatal(got)
	}
	call("shell", map[string]any{"command": "sh", "args": []string{"-c", "true"}, "timeout": 0}, true)
	call("shell", map[string]any{"command": "sh", "args": []string{"-c", "true"}, "timeout": 601}, true)
}
