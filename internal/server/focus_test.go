package server

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise the wire schema and handlers together. A profile must enforce its
// operation boundary even when a client sends a request without listing tools.
func TestFocusSession(t *testing.T) {
	c := autoFixture(t)
	c.Focus = true
	c.Shell = true
	c.InspectTools = false
	c.Limits.Strip = true
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	ctx := t.Context()
	a, b := mcp.NewInMemoryTransports()
	srv, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	list, err := client.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 1 || list.Tools[0].Name != "condense" {
		t.Fatal(err, list)
	}
	data, err := json.Marshal(list.Tools[0])
	if err != nil || len(data) > 600 {
		t.Fatalf("catalog %d bytes: %s (%v)", len(data), data, err)
	}
	var tool struct {
		InputSchema struct {
			Properties map[string]struct{ Enum []string }
		}
	}
	if err := json.Unmarshal(data, &tool); err != nil {
		t.Fatal(err)
	}
	fields := tool.InputSchema.Properties
	if !slices.Equal(fields["op"].Enum, []string{"brief", "read", "locate", "select"}) {
		t.Fatal(fields)
	}
	for _, name := range []string{"cache", "command", "files", "global", "timeout", "diagnostics", "strip_noise"} {
		if _, ok := fields[name]; ok {
			t.Errorf("advertised %q", name)
		}
	}
	call := func(args map[string]any) (string, bool) {
		t.Helper()
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil || result == nil || result.IsError {
			return "", false
		}
		if len(result.Content) != 1 {
			t.Fatal("missing text", result)
		}
		return result.Content[0].(*mcp.TextContent).Text, true
	}
	for _, bad := range []map[string]any{
		{"op": "shell", "command": "disabled"},
		{"op": "analytics"}, {"op": "snapshot", "path": "source.go"},
		{"op": "batch", "files": []map[string]string{{"path": "source.go"}}},
		{"op": "read", "path": "source.go", "cache": true},
		{"op": "read", "path": "source.go", "args": []string{"unused"}},
		{"op": "read", "path": "../source.go"}, {"op": "read", "path": "source.go", "strip_noise": true},
		{"op": "brief", "task": "Explain source.go", "path": "config.json"},
		{"op": "brief", "task": "Explain source.go and config.json", "path": "source.go"},
		{"op": "brief", "task": "Explain source.go", "path": "../source.go"},
		{"op": "brief", "task": "1. Read source.go\n2. Read config.json", "path": "source.go"},
		{"op": "brief", "task": "Explain source.go", "match": "package"},
		{"op": "select", "path": "source.go", "name": "unknown", "match": "package"},
		{"op": "locate", "match": "placeOrder", "task": "extra"},
	} {
		if _, ok := call(bad); ok {
			t.Errorf("accepted %v", bad)
		}
	}
	original, ok := call(map[string]any{"op": "brief", "task": "Explain source.go"})
	if !ok || !strings.Contains(original, "placeOrder") {
		t.Fatal(original)
	}
	for _, path := range []string{"source.go", filepath.Join(c.Root, "source.go")} {
		got, ok := call(map[string]any{"op": "brief", "task": "Explain source.go", "path": path})
		if !ok || got != original {
			t.Errorf("redundant path %q changed result to %q", path, got)
		}
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"op": "select", "name": "values", "args": []string{"config.json#/dev", "config.json#/api/port"}}, "[false,12345678901234567890]"},
		{map[string]any{"op": "select", "name": "capture", "path": "source.go", "args": []string{"package (.+)"}}, `"values":["main"]`},
		{map[string]any{"op": "locate", "args": []string{"placeOrder", "sendEmail"}, "name": "summary"}, "Files containing all terms (1)"},
		{map[string]any{"op": "select", "path": "source.go", "args": []string{"package", "sendEmail"}, "since": "page"}, "sendEmail"},
		{map[string]any{"op": "read", "path": "source.go", "start_line": 2, "end_line": 2}, "2: func placeOrder"},
		{map[string]any{"op": "read", "path": "source.go", "match": "sendEmail", "context": 1}, "package main"},
	} {
		got, ok := call(tc.args)
		if !ok || !strings.Contains(got, tc.want) {
			t.Errorf("%v gave %q", tc.args, got)
		}
	}
}
