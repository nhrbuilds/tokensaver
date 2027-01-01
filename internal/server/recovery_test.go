package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/condense"
)

// TestRecoveryMessages covers the errors a focus agent hit in a live trial.
// Each must say how to recover, so the next call is a valid one.
func TestRecoveryMessages(t *testing.T) {
	root := t.TempDir()
	var log strings.Builder
	for i := range 745 {
		log.WriteString("INFO module finished " + strings.Repeat("x", i%7) + "\n")
	}
	files := map[string]string{"tests.log": log.String(), "short.log": "a\nb", "src/app.go": "package app\n\nfunc Discount() {}\n"}
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := Config{Root: root, InspectTools: true, Focus: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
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
	call := func(args map[string]any) (string, bool) {
		t.Helper()
		r, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return r.Content[0].(*mcp.TextContent).Text, r.IsError
	}
	for _, c := range []struct {
		args    map[string]any
		want    string
		failure bool
	}{
		{map[string]any{"op": "read", "path": "tests.log", "start_line": 746, "end_line": 750}, "the file has 745 lines", true},
		{map[string]any{"op": "read", "path": "short.log", "start_line": 3, "end_line": 3}, "the file has 2 lines", true},
		{map[string]any{"op": "locate", "path": "tests.log", "match": "error"}, `Use {"op":"read","match":"error","path":"tests.log"}`, true},
		{map[string]any{"op": "locate", "path": "tests.log", "args": []string{"FAIL", "panic"}}, `Use {"op":"select","args":["FAIL","panic"],"path":"tests.log"}`, true},
		{map[string]any{"op": "read", "path": "tests.log", "task": "find the error"}, "Retry the same call without task", true},
		{map[string]any{"op": "read", "path": "tests.log"}, "over budget: the complete result has 745 lines. For the whole selection use", true},
		{map[string]any{"op": "locate", "path": filepath.Join(root, "tests.log"), "match": "error"}, `"path":"tests.log"`, true},
		{map[string]any{"op": "locate", "path": "src", "match": "x", "context": 2}, "use read with path, match and context", true},
		{map[string]any{"op": "locate", "path": filepath.Join(root, "src"), "match": "Discount"}, `"src/app.go":3`, false},
		{map[string]any{"op": "locate", "path": root, "match": "Discount"}, `"src/app.go"`, false},
		{map[string]any{"op": "locate", "path": filepath.Dir(root), "match": "Discount"}, "must be inside the project", true},
	} {
		got, failed := call(c.args)
		if failed != c.failure || !strings.Contains(got, c.want) {
			t.Errorf("%v: failed=%t %q, want %q", c.args, failed, got, c.want)
		}
	}
	// The valid range still works, and the last line is readable.
	if got, failed := call(map[string]any{"op": "read", "path": "tests.log", "start_line": 745, "end_line": 745}); failed || !strings.HasPrefix(got, "745: ") {
		t.Fatal(got)
	}
}
