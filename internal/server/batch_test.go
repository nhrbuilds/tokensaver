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

// A budgeted batch that fits is exact. A batch that cannot fit is refused as
// a whole, never silently truncated; a per-file error leaves the other files
// readable.
func TestBatchRead(t *testing.T) {
	dir := t.TempDir()
	c := Config{Root: dir, BatchOnly: true, Limits: condense.Limits{Chars: 160, Lines: 10}}
	for name, data := range map[string]string{"a": strings.Repeat("界界界界\n", 500), "b": "kept\ninvoice_region = cobalt\nother"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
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
		t.Fatal(list)
	}
	// A file too large for its share is refused with a clear budget error, and
	// no partial content leaks through.
	files := []map[string]any{{"path": "a"}, {"path": "b", "match": "invoice_region"}}
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "batch", "files": files}})
	if err != nil {
		t.Fatal(err)
	}
	text := result.Content[0].(*mcp.TextContent).Text
	if !result.IsError || !strings.Contains(text, "budget") {
		t.Fatalf("an over-budget batch must be refused: isError=%v %q", result.IsError, text)
	}
	if !strings.Contains(text, "invoice_region = cobalt") || strings.Contains(text, "界") {
		t.Fatal("refused file must not hide complete siblings or leak a prefix", text)
	}
	// A path escaping the root is reported as a per-file failure while the
	// readable file still comes through whole.
	partialFiles := append([]map[string]any{{"path": "b", "match": "invoice_region"}}, map[string]any{"path": "../outside"})
	result, err = client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "batch", "files": partialFiles}})
	if err != nil {
		t.Fatal(err)
	}
	text = result.Content[0].(*mcp.TextContent).Text
	if !result.IsError || !strings.Contains(text, "2: invoice_region = cobalt") {
		t.Fatalf("unexpected batch result: isError=%v %q", result.IsError, text)
	}
}

func TestBatchOversizedLog(t *testing.T) {
	c := Config{Root: t.TempDir(), BatchOnly: true, Quiet: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	log := strings.Repeat("=== RUN   TestRow\n", 500) + "got 1 want 2\n--- FAIL: TestCase\n"
	source := strings.Repeat("line of source\n", 140)
	for name, data := range map[string]string{"run.log": log, "source.go": source} {
		if err := os.WriteFile(filepath.Join(c.Root, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, idx := range []int{0, 1} {
		files := make([]ReadInput, 2)
		files[idx], files[1-idx] = ReadInput{Path: "run.log"}, ReadInput{Path: "source.go"}
		r, _, err := c.Batch(t.Context(), BatchInput{Files: files})
		if err != nil || !r.IsError {
			t.Fatalf("expected an explicit per-file refusal: %v %v", r, err)
		}
		text := r.Content[0].(*mcp.TextContent).Text
		if strings.Contains(text, "TestRow") || !strings.Contains(text, "retry with match") || !strings.Contains(text, source) || !fits(text, c.Limits) {
			t.Fatalf("bad batch: %q", text)
		}
		radius := 2
		files[idx].Match, files[idx].Context = "FAIL", &radius
		r, _, err = c.Batch(t.Context(), BatchInput{Files: files})
		if err != nil || r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "501- got 1 want 2\n502: --- FAIL: TestCase") {
			t.Fatalf("missing diagnostic: %v %v", r, err)
		}
	}
}

func TestBatchBounds(t *testing.T) {
	c := Config{Limits: condense.Limits{Chars: 10, Lines: 2}}
	for _, files := range [][]ReadInput{nil, make([]ReadInput, maxBatch+1), {{Path: "one"}, {Path: "two"}}, {{}}} {
		if _, _, err := c.Batch(context.Background(), BatchInput{Files: files}); err == nil {
			t.Fatal("expected invalid batch")
		}
	}
}
