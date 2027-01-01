package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

func TestInspectionTools(t *testing.T) {
	for _, noCache := range []bool{false, true} {
		c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 2000, Lines: 40}, Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache"), TTL: time.Minute}, InspectTools: true, NoCache: noCache}
		ctx := context.Background()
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
		list, err := client.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Tools) != 1 || list.Tools[0].Name != "condense" {
			t.Fatal(list.Tools)
		}
		call := func(op string, input map[string]any, fail bool) string {
			t.Helper()
			if input == nil {
				input = map[string]any{}
			}
			input["op"] = op
			result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: input})
			if err != nil {
				t.Fatal(err)
			}
			if result.IsError != fail {
				t.Fatalf("%s: %v", op, result.Content)
			}
			return result.Content[0].(*mcp.TextContent).Text
		}
		write := func(path, data string) {
			if err := os.WriteFile(filepath.Join(c.Root, path), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		write("Store.cs", "class Store { public int Total(int count) => count * 3; }")
		write("price.go", "package p\nfunc Price() int{return 2}\n")
		write("test.log", strings.Repeat("skip\n", 100)+"panic: boom\nnext\n")
		if s := call("symbols", map[string]any{"name": "Total", "language": "dotnet", "source": true}, false); !strings.Contains(s, "=> count * 3;") {
			t.Fatal(s)
		}
		call("symbols", map[string]any{"name": "Total", "language": "go"}, true)
		if s := call("symbols", map[string]any{"name": "Price", "language": "go", "source": true}, false); !strings.Contains(s, "return 2") {
			t.Fatal(s)
		}
		if s := call("log", map[string]any{"path": "test.log", "context": 0}, false); !strings.Contains(s, "101 panic") || strings.Contains(s, "next") {
			t.Fatal(s)
		}
		call("log", map[string]any{"path": "../outside"}, true)
		call("log", map[string]any{"path": "test.log", "context": 21}, true)
		if noCache {
			call("snapshot", map[string]any{"path": "price.go"}, true)
			if _, err := os.Stat(c.Store.Dir); !os.IsNotExist(err) {
				t.Fatal(err)
			}
			continue
		}
		var snap inspect.Snapshot
		if err := json.Unmarshal([]byte(call("snapshot", map[string]any{"path": "price.go"}, false)), &snap); err != nil {
			t.Fatal(err)
		}
		if snap.Full == nil || len(snap.Revision) != 64 {
			t.Fatal(snap)
		}
		if got := call("snapshot", map[string]any{"path": "price.go", "since": snap.Revision}, false); !strings.Contains(got, "unchanged") {
			t.Fatal(got)
		}
		call("snapshot", map[string]any{"path": "price.go", "since": "invalid"}, true)
	}
}
