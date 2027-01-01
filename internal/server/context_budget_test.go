package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/condense"
)

// The tools/list reply is injected into the model's context by every client
// on every session, so its size is a fixed tax on each conversation. The
// single merged tool must keep that tax small: one tool, and a serialized
// definition well under the budget below. A new field or a longer description
// that pushes the definition past the budget fails here.
func TestToolsListContextBudget(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	dir := t.TempDir()
	c := Config{Root: dir, Shell: true, InspectTools: true, Limits: condense.Limits{Chars: 160, Lines: 10}}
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
		t.Fatalf("expected exactly the condense tool, got %d tools", len(list.Tools))
	}
	data, err := json.Marshal(list.Tools[0])
	if err != nil {
		t.Fatal(err)
	}
	const budget = 1500
	if len(data) > budget {
		t.Fatalf("tools/list definition is %d bytes, over the %d byte context budget: %s", len(data), budget, data)
	}
	t.Logf("condense tool definition: %d bytes", len(data))
}

func TestReadOnlyCatalog(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	c := Config{Root: t.TempDir(), BatchOnly: true, NoCache: true}
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(t.Context(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "probe", Version: "1"}, nil).Connect(t.Context(), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	list, err := client.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(list.Tools[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"shell", "symbols", "snapshot", "log", "analytics", "since", "refs", "locate", "pointer", "brief", "task"} {
		if strings.Contains(string(data), op) {
			t.Errorf("advertises %s", op)
		}
		if _, _, err := c.condense(t.Context(), CondenseInput{Op: op}); err == nil {
			t.Errorf("allowed %s", op)
		}
	}
}
