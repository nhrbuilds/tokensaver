package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// Unit tests must never create usage records in the developer's home.
func TestMain(m *testing.M) {
	os.Setenv("TOKENSAVER_ANALYTICS", "off")
	os.Exit(m.Run())
}

func TestMCPAnalytics(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	for _, name := range []string{"private-a", "private-b"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(strings.Repeat("sensitive text\n", 100)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c := Config{Root: root, InspectTools: true, Store: cache.Store{Dir: filepath.Join(home, "cache"), TTL: time.Minute}, Limits: condense.Limits{Chars: 8000, Lines: 400}}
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
	call := func(op string, args map[string]any) string {
		args["op"] = op
		result, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil || result.IsError {
			t.Fatal(result, err)
		}
		return result.Content[0].(*mcp.TextContent).Text
	}
	body := call("batch", map[string]any{"files": []map[string]any{{"path": "private-a"}, {"path": "private-b"}}})
	for i := 0; i < 2; i++ {
		body += call("read", map[string]any{"path": "private-a", "cache": true})
	}
	report := call("analytics", map[string]any{"by": "tool"})
	if !strings.Contains(report, "batch_read") || !strings.Contains(report, "cached_read") {
		t.Fatal(report)
	}
	impact := call("analytics", map[string]any{"by": "impact"})
	if !strings.Contains(impact, "By impact") || !strings.Contains(impact, "all\t3\t") ||
		strings.Contains(impact, "private-") || strings.Contains(impact, root) {
		t.Fatal(impact)
	}
	dir, _ := analytics.Directory()
	r, err := (analytics.Query{Period: "all"}).Report(dir, root, time.Now(), 0)
	if err != nil {
		t.Fatal(err)
	}
	v := r.Rows[0]
	if v.Calls != 3 || v.SavedCalls != 1 || v.Hits != 1 || v.Misses != 1 || v.Original != 6000 || v.Returned != int64(len(body)) {
		t.Fatal(v)
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil || strings.Contains(string(data), "private-") || strings.Contains(string(data), root) || strings.Contains(string(data), "sensitive") {
			t.Fatal("unexpected analytics content")
		}
	}
}
