package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/run"
)

func TestCheckShellMCP(t *testing.T) {
	c, root := filterShellConfig(t)
	c.InspectTools, c.NoCache = true, true
	args := map[string]any{"command": "bash", "args": []string{"gen.sh"}, "since": "check"}
	first, failed := callShellTool(t, c, args)
	tag, body, _ := strings.Cut(first, "\n")
	if failed || run.ValidateCheck(tag) != nil || !strings.Contains(body, "tokensaver recall ") {
		t.Fatal(first)
	}
	args["since"] = tag
	second, failed := callShellTool(t, c, args)
	if failed || !strings.HasPrefix(second, "check unchanged\ntokensaver recall ") {
		t.Fatal(second)
	}
	// A change in a filtered-out line must invalidate the header.
	if err := os.WriteFile(filepath.Join(root, "gen.sh"), []byte("for i in $(seq 1 500); do echo \"record $i,value-$i\"; done\necho another\n"), 0600); err != nil {
		t.Fatal(err)
	}
	third, failed := callShellTool(t, c, args)
	if failed || !strings.HasPrefix(third, "check:") || strings.HasPrefix(third, tag) {
		t.Fatal(third)
	}
	args["args"] = []string{"-c", "echo check unchanged; exit 9"}
	for range 2 {
		text, failed := callShellTool(t, c, args)
		if !failed || !strings.HasPrefix(text, run.NoCheck) || !strings.Contains(text, "9") {
			t.Fatal(text, failed)
		}
	}
	delete(args, "since")
	text, _ := callShellTool(t, c, args)
	if strings.HasPrefix(text, run.NoCheck) {
		t.Fatal("check state leaked")
	}
}

func TestCheckShellRequiresExplicitInvocation(t *testing.T) {
	c, root := filterShellConfig(t)
	for _, tc := range []struct {
		shell, inspect, batch, cache bool
		since                        string
	}{
		{false, true, false, false, "check"}, {true, false, false, false, "check"}, {true, true, true, false, "check"}, {true, true, false, true, "check"},
		{true, true, false, false, "check:bogus"}, {true, true, false, false, "view"}, {true, true, false, false, "delta"},
		{true, true, false, false, "lines"},
	} {
		c.Shell, c.InspectTools, c.BatchOnly = tc.shell, tc.inspect, tc.batch
		a := CondenseInput{Op: "shell", Command: "bash", Args: []string{"-c", "echo yes > ran"}, Since: tc.since, Cache: tc.cache}
		if res, _, err := c.condense(t.Context(), a); err == nil || res != nil {
			t.Fatal(tc, res, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "ran")); !os.IsNotExist(err) {
		t.Fatal("executed on invalid request")
	}
}

func TestCheckIncompleteShell(t *testing.T) {
	c := Config{Root: t.TempDir(), check: &commandCheck{request: run.CheckRequest{Since: "check"}}}
	for _, mode := range []string{"cut", "overflow", "rewrite", "cancel", "error"} {
		ctx, cancel := context.WithCancel(t.Context())
		if mode == "cancel" {
			cancel()
		}
		b := limitedBuffer{cut: mode == "cut", overflow: mode == "overflow"}
		block := &mcp.TextContent{Text: "check unchanged\n"}
		res := &mcp.CallToolResult{IsError: mode == "error", Content: []mcp.Content{block}}
		c.finishShell(ctx, res, &b, []string{"example"}, mode == "rewrite")
		cancel()
		if !strings.HasPrefix(block.Text, run.NoCheck+"check unchanged") {
			t.Fatal(mode, block.Text)
		}
	}
}

func TestCheckShellDelta(t *testing.T) {
	c, root := filterShellConfig(t)
	c.InspectTools = true
	c.Store = cache.Store{Dir: filepath.Join(t.TempDir(), "digests"), TTL: time.Minute}
	a := map[string]any{"command": "bash", "args": []string{"-c", "cat data"}, "since": "delta"}
	path := filepath.Join(root, "data")
	write := func(end string) {
		if err := os.WriteFile(path, []byte(strings.Repeat("line\n", 40)+end), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// No analyzer or configured filter, so the first result is byte exact.
	c.Filters = nil
	write("abc")
	text, failed := callShellTool(t, c, a)
	tag, rest, ok := strings.Cut(text, " full\n")
	if failed || !ok || !strings.HasSuffix(rest, "abc") {
		t.Fatal(text)
	}
	a["since"] = tag
	if text, failed = callShellTool(t, c, a); failed || text != "delta unchanged\n" {
		t.Fatal(text)
	}
	write("xyz")
	if text, failed = callShellTool(t, c, a); failed || !strings.HasSuffix(text, " edits\n"+`[[41,1,"xyz"]]`) {
		t.Fatal(text)
	}
	c.NoCache = true
	if _, failed = callShellTool(t, c, a); !failed {
		t.Fatal("delta available on --no-cache")
	}
}
