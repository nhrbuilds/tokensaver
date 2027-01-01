package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/condense"
)

// BenchmarkCondenseRead measures one in-memory read call end to end: schema
// validation, the handler, rendering and the reply. It is the latency a tool
// call adds on top of the model turn.
func BenchmarkCondenseRead(b *testing.B) {
	dir := b.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.go"), []byte(strings.Repeat("func handler() error { return nil }\n", 10)), 0o600); err != nil {
		b.Fatal(err)
	}
	c := Config{Root: dir, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	ctx := context.Background()
	a, t := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "bench", Version: "1"}, nil).Connect(ctx, t, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer cl.Close()
	args := map[string]any{"op": "read", "path": "app.go"}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkToolsList(b *testing.B) {
	c := Config{Root: b.TempDir(), InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	ctx := context.Background()
	a, t := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "bench", Version: "1"}, nil).Connect(ctx, t, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer cl.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := cl.ListTools(ctx, nil); err != nil {
			b.Fatal(err)
		}
	}
}
