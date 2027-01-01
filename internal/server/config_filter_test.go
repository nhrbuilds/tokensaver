package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
	"tokensaver/internal/recall"
)

// condensingTOML keeps only lines mentioning "value-" and cuts long output,
// which a 500-line generated stream satisfies.
const condensingTOML = `
[filters.gen]
description = "keep the first lines and cut"
match_command = "bash"
head_lines = 3
truncate_lines_at = 80
`

func filterShellConfig(t *testing.T) (Config, string) {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skipf("fixture needs bash: %v", err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	script := "for i in $(seq 1 500); do echo \"record $i,value-$i\"; done\n"
	if err := os.WriteFile(filepath.Join(dir, "gen.sh"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(home, "filters.toml")
	if err := os.WriteFile(userFile, []byte(condensingTOML), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 30 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Filters: filters.New(filters.Options{UserFile: userFile, NoBuiltins: true}),
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
	}
	return c, dir
}

func callShellTool(t *testing.T, c Config, args map[string]any) (string, bool) {
	t.Helper()
	// The MCP transport also covers report parsing, recall writes and the
	// reply. Keep that deadline separate from the command's own timeout.
	ctx, cancel := context.WithTimeout(t.Context(), max(30*time.Second, 2*c.Timeout))
	defer cancel()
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
	args["op"] = "shell"
	r, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Content) != 1 {
		t.Fatalf("unexpected content: %+v", r)
	}
	return r.Content[0].(*mcp.TextContent).Text, r.IsError
}

func TestFilteredShellCondenses(t *testing.T) {
	c, dir := filterShellConfig(t)
	got, isErr := callShellTool(t, c, map[string]any{"command": "bash", "args": []string{"gen.sh"}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	if !strings.Contains(got, "value-1") || strings.Contains(got, "value-250") {
		t.Fatalf("filter head not applied: %q", got)
	}
	if !strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("recall hint missing: %q", got)
	}
	// The recall entry reproduces the raw output.
	id := got[strings.LastIndex(got, "recall ")+len("recall "):]
	id = strings.TrimSpace(id)
	entry, raw, err := c.Recall.Load(id)
	if err != nil {
		t.Fatalf("recall load: %v", err)
	}
	if entry.Exit != 0 {
		t.Fatalf("recall exit = %d", entry.Exit)
	}
	if !strings.Contains(string(raw), "record 500,value-500") {
		t.Fatalf("raw output incomplete: %d bytes", len(raw))
	}
	_ = dir
}

func TestFilteredShellPreservesOutputWhenFilterErasesEverything(t *testing.T) {
	c, _ := filterShellConfig(t)
	c.Limits = condense.Limits{Chars: 20000, Lines: 600}
	original := applyFilter
	t.Cleanup(func() { applyFilter = original })
	for _, blank := range []string{"", " \t\n"} {
		called := false
		applyFilter = func(*filters.Entry, string, int) (string, error) {
			called = true
			return blank, nil
		}
		got, failed := callShellTool(t, c, map[string]any{"command": "bash", "args": []string{"gen.sh"}})
		if failed || !called || !strings.Contains(got, "record 500,value-500") || strings.Contains(got, "tokensaver recall ") {
			t.Fatalf("filter %q erased the output or returned a recall hint: %.150q", blank, got)
		}
	}
}

func TestFilteredShellNeverWorse(t *testing.T) {
	// A filter that expands its input must lose against the raw output.
	expanding := `
[filters.expand]
description = "expand every line"
match_command = "cat"
replace = [
  { pattern = "record", replacement = "record record record record record" },
]
`
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("record one\nrecord two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(home, "filters.toml")
	if err := os.WriteFile(userFile, []byte(expanding), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 30 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Filters: filters.New(filters.Options{UserFile: userFile, NoBuiltins: true}),
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "cat", "args": []string{"small.txt"}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	// The expanded form must not win: raw output has 2 "record" words,
	// the expansion has 10.
	if strings.Count(got, "record") != 2 {
		t.Fatalf("expanding filter was applied: %q", got)
	}
}

func TestFilteredShellFailsRaw(t *testing.T) {
	// A failing filter (broken via panic injection) falls back to raw.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("record one\nrecord two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	userFile := filepath.Join(home, "filters.toml")
	toml := `
[filters.cat]
description = "condense cat"
match_command = "cat"
head_lines = 1
`
	if err := os.WriteFile(userFile, []byte(toml), 0600); err != nil {
		t.Fatal(err)
	}
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 30 * time.Second,
		Limits:  condense.Limits{Chars: 8000, Lines: 200},
		Filters: filters.New(filters.Options{UserFile: userFile, NoBuiltins: true}),
	}
	original := applyFilter
	applyFilter = func(*filters.Entry, string, int) (string, error) { return "", context.Canceled }
	t.Cleanup(func() { applyFilter = original })
	got, isErr := callShellTool(t, c, map[string]any{"command": "cat", "args": []string{"small.txt"}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	if !strings.Contains(got, "one") || !strings.Contains(got, "two") {
		t.Fatalf("raw fallback lost output: %q", got)
	}
}

// The capture budget is exact: at exactly 10 MiB the filter still runs on
// the whole stream; one byte more switches to the generic condenser and
// must not claim a recall hint for bytes it never kept.
func TestFilteredShellBudgetBoundary(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bytes   int
		wantCut bool
	}{
		{"exactly the budget", 10 << 20, false},
		{"one byte over", 10<<20 + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := filterShellConfig(t)
			got, isErr := callShellTool(t, c, map[string]any{
				"command": "bash",
				"args":    []string{"-c", "head -c " + fmt.Sprint(tc.bytes) + " /dev/zero | tr '\\0' 'x'"},
			})
			if isErr {
				t.Fatalf("tool errored: %s", got)
			}
			hasHint := strings.Contains(got, "tokensaver recall ")
			if tc.wantCut && hasHint {
				t.Fatalf("overflow path must not hint at stored bytes: %q", got[:120])
			}
			if !tc.wantCut && !hasHint {
				t.Fatalf("filter path must store and hint: %q", got[:120])
			}
			// Either way the agent sees at most a condenser window, never
			// the 10 MiB stream.
			if len(got) > 20000 {
				t.Fatalf("output not condensed: %d bytes", len(got))
			}
		})
	}
}

// Without a recall store a cut view would have no way back, so the complete
// output reaches the agent.
func TestFilteredShellRecallStoreFailure(t *testing.T) {
	c, _ := filterShellConfig(t)
	// The recall directory itself is a regular file, so every Save fails.
	if err := os.WriteFile(c.Recall.Dir, []byte("a file where the recall dir goes"), 0600); err != nil {
		t.Fatal(err)
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "bash", "args": []string{"gen.sh"}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	if strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("hint must be absent when the store fails: %q", got)
	}
	for _, want := range []string{"record 1,value-1\n", "record 250,value-250\n", "record 500,value-500\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("output is not complete, missing %q: %q", want, got)
		}
	}
}

// A generic-family command with no analyzer (plain ls) on the server path
// is lossless: the full listing reaches the agent, so there is no recall
// hint and nothing stored. ls -la would take the analyzer path instead,
// which discloses its column cut with a hint by design.
func TestFilteredShellGenericIsLossless(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	big := filepath.Join(dir, "lots")
	if err := os.MkdirAll(big, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300; i++ {
		if err := os.WriteFile(filepath.Join(big, fmt.Sprintf("item-%03d.txt", i)), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cacheDir := filepath.Join(home, "cache")
	c := Config{
		Root:    dir,
		Shell:   true,
		Timeout: 30 * time.Second,
		Limits:  condense.Limits{Chars: 65536, Lines: 2000},
		Recall:  recall.Store{Dir: filepath.Join(home, "recall")},
		Store:   cache.Store{Dir: cacheDir, TTL: time.Minute},
	}
	got, isErr := callShellTool(t, c, map[string]any{"command": "ls", "args": []string{"lots"}})
	if isErr {
		t.Fatalf("tool errored: %s", got)
	}
	if strings.Contains(got, "tokensaver recall ") {
		t.Fatalf("lossless output must not carry a hint: %q", got[:200])
	}
	for _, want := range []string{"item-000.txt", "item-299.txt"} {
		if !strings.Contains(got, want) {
			t.Fatalf("lossless listing dropped %s", want)
		}
	}
	if entries, _ := c.Recall.List(); len(entries) != 0 {
		t.Fatalf("nothing should have been stored, got %d entries", len(entries))
	}
}
