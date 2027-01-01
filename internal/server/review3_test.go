package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

func reviewClient(t *testing.T, c Config) func(map[string]any) (string, bool) {
	t.Helper()
	ctx := t.Context()
	a, b := mcp.NewInMemoryTransports()
	s, err := c.Server().Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	cl, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	return func(args map[string]any) (string, bool) {
		t.Helper()
		r, err := cl.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return r.Content[0].(*mcp.TextContent).Text, r.IsError
	}
}

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// A last line without a newline that fills the read buffer exactly.
func TestPastEOFCountsFullBufferLine(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"two.txt": "a\n" + strings.Repeat("x", 32<<10),
		"one.txt": strings.Repeat("x", 64<<10),
	})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 100000, Lines: 2000}})
	for name, want := range map[string]string{"two.txt": "the file has 2 lines", "one.txt": "the file has 1 line"} {
		got, failed := call(map[string]any{"op": "read", "path": name, "start_line": 3, "end_line": 4})
		if !failed || !strings.Contains(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

// The line count is offered only when it is the file's own line count.
func TestOverBudgetCountOnlyForExactFileReads(t *testing.T) {
	root := t.TempDir()
	noisy := strings.Repeat("row   \n\n\n\n", 300)
	writeFiles(t, root, map[string]string{"noisy.log": noisy})
	for i := range 300 {
		writeFiles(t, root, map[string]string{"dir/f" + strings.Repeat("a", 20) + string(rune('a'+i%26)) + string(rune('a'+i/26)): ""})
	}
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 1000, Lines: 100}})
	for _, args := range []map[string]any{
		{"op": "read", "path": "noisy.log", "strip_noise": true},
		{"op": "read", "path": "dir"},
	} {
		got, failed := call(args)
		if !failed || !strings.HasPrefix(got, "over budget: ") || strings.Contains(got, "complete result has") {
			t.Errorf("%v: %q", args, got)
		}
	}
	got, _ := call(map[string]any{"op": "read", "path": "noisy.log", "strip_noise": false})
	if !strings.Contains(got, "complete result has 1200 lines") {
		t.Error(got)
	}
}

// No call is suggested for a literal that read and select would refuse.
func TestLocateSuggestionAvoidsRefusedMatch(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.log": "x\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	for _, match := range []string{"a\nb", strings.Repeat("m", 513)} {
		got, failed := call(map[string]any{"op": "locate", "path": "a.log", "match": match})
		if !failed || strings.Contains(got, `{"op":`) || !strings.Contains(got, noReplacement) {
			t.Errorf("%q: %q", match[:3], got)
		}
	}
}

func TestReviewFailureKinds(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "x\n", "b.txt": "y\n"})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	call := reviewClient(t, c)
	long := strings.Repeat("n", 200)
	writeFiles(t, root, map[string]string{long: "x\n"})
	for _, step := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"op": "locate"}, analytics.KindArguments},
		{map[string]any{"op": "locate", "match": "x", "name": "bogus"}, analytics.KindArguments},
		{map[string]any{"op": "locate", "match": "x", "name": "columns"}, analytics.KindArguments},
		{map[string]any{"op": "locate", "match": "x", "name": "columns", "context": 5000}, analytics.KindArguments},
		{map[string]any{"op": "locate", "match": "x", "cache": true}, analytics.KindArguments},
		{map[string]any{"op": "batch", "files": []map[string]any{{"path": "a.txt"}, {"path": "gone"}}}, analytics.KindNotFound},
		{map[string]any{"op": "batch", "files": []map[string]any{{"path": "a.txt"}, {"path": "b.txt", "start_line": 9, "end_line": 9}}}, analytics.KindArguments},
		{map[string]any{"op": "batch", "files": []map[string]any{{"path": "a.txt"}, {}}}, analytics.KindArguments},
		{map[string]any{"op": "batch", "files": []map[string]any{{"path": long}, {"path": long}}, "max_chars": 100}, analytics.KindBudget},
	} {
		before := len(kinds(t, root))
		if _, failed := call(step.args); !failed {
			t.Fatalf("%v succeeded", step.args)
		}
		got := kinds(t, root)
		if len(got) != before+1 || !strings.HasSuffix(got[before], ":"+step.want) {
			t.Errorf("%v: %v, want %s", step.args, got[before:], step.want)
		}
	}
}

func TestRefusedInputKinds(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "x\n", "dir/b.txt": "y\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	many := make([]map[string]any, maxBatch+1)
	for i := range many {
		many[i] = map[string]any{"path": "a.txt"}
	}
	for _, args := range []map[string]any{
		{"op": "batch", "files": many},
		{"op": "batch"},
		{"op": "batch", "since": "view", "strip_noise": true, "files": []map[string]any{{"path": "a.txt"}}},
		{"op": "read", "path": "dir", "start_line": 1, "end_line": 2},
	} {
		before := len(kinds(t, root))
		if got, failed := call(args); !failed {
			t.Fatalf("%v succeeded: %q", args["op"], got)
		}
		got := kinds(t, root)
		if len(got) != before+1 || !strings.HasSuffix(got[before], ":"+analytics.KindArguments) {
			t.Errorf("%v: %v", args["op"], got[before:])
		}
	}
}

// A directory refuses line ranges, so its hint must not offer them.
func TestOverBudgetListingHint(t *testing.T) {
	root := t.TempDir()
	for i := range 300 {
		writeFiles(t, root, map[string]string{"dir/entry" + strings.Repeat("a", 20) + string(rune('a'+i%26)) + string(rune('a'+i/26)): ""})
	}
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 1000, Lines: 100}})
	got, failed := call(map[string]any{"op": "read", "path": "dir"})
	if !failed || strings.Contains(got, "start_line") || !strings.Contains(got, "over budget: the directory listing does not fit") {
		t.Fatal(got)
	}
}
