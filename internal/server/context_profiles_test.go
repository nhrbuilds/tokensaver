package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/condense"
)

// Measure the fixed tools/list cost of every server profile. The single
// merged tool is injected into the model context each session, so each
// profile's serialized definition must stay inside the budget.
func TestToolsListSizesByProfile(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	dir := t.TempDir()
	limits := condense.Limits{Chars: 8000, Lines: 200}
	profiles := []struct {
		name string
		c    Config
	}{
		{"default", Config{Root: dir, Limits: limits}},
		{"inspect", Config{Root: dir, InspectTools: true, Limits: limits}},
		{"inspect+shell", Config{Root: dir, InspectTools: true, Shell: true, Limits: limits}},
		{"focus", Config{Root: dir, InspectTools: true, Focus: true, Limits: limits}},
		{"batch-only", Config{Root: dir, BatchOnly: true, NoCache: true, Limits: limits}},
	}
	const budget = 1500
	for _, p := range profiles {
		t.Run(p.name, func(t *testing.T) {
			ctx := context.Background()
			a, b := mcp.NewInMemoryTransports()
			s, err := p.c.Server().Connect(ctx, a, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer cl.Close()
			list, err := cl.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(list.Tools) != 1 || list.Tools[0].Name != "condense" {
				t.Fatalf("expected the single condense tool, got %d", len(list.Tools))
			}
			data, err := json.Marshal(list.Tools[0])
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: condense definition %d bytes", p.name, len(data))
			limit := budget
			switch p.name {
			case "inspect":
				limit = 1312
			case "focus":
				limit = 598
			}
			if p.c.InspectTools && !p.c.BatchOnly {
				for _, unit := range []string{"context", "lines for read/select", "chars for columns/locate"} {
					if !strings.Contains(list.Tools[0].Description, unit) {
						t.Errorf("missing %q: %s", unit, data)
					}
				}
			}
			if len(data) > limit {
				t.Fatalf("%s definition is %d bytes, over the %d byte budget", p.name, len(data), limit)
			}
		})
	}
}
