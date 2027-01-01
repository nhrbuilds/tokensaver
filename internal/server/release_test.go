package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

// Compare complete canonical replies and analytics classifications against the
// pre-release worktree. TestReplayPreservesCanonicalAndRefusedCalls covers the
// separate repair corpus.
func TestV1Preservation(t *testing.T) {
	analyticsHome(t)
	replies := map[string]replayReply{}
	for _, profile := range []string{"default", "inspect", "focus"} {
		c := Config{Root: t.TempDir(), InspectTools: profile != "default", Focus: profile == "focus", Limits: condense.Limits{Chars: 8000, Lines: 200}}
		writeFiles(t, c.Root, map[string]string{"rows.txt": "A\nB\nC\nD\nE\n"})
		call := reviewClient(t, c)
		save := func(a map[string]any) {
			text, failed := call(a)
			events := kinds(t, c.Root)
			key, _ := json.Marshal(a)
			replies[profile+" "+string(key)] = replayReply{Text: text, Error: failed, Kind: events[len(events)-1]}
		}
		for _, op := range []string{"read", "select"} {
			if op == "select" && !c.InspectTools {
				continue
			}
			for line := 1; line <= 5; line++ {
				save(map[string]any{"op": op, "path": "rows.txt", "start_line": line, "end_line": 5})
			}
		}
		save(map[string]any{"op": "read", "path": "rows.txt"})
		save(map[string]any{"op": "read", "path": "rows.txt", "start_line": -1, "end_line": 2})
	}
	data, err := json.MarshalIndent(replies, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/v1-preservation.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(data)+"\n" {
		t.Fatalf("preservation replies changed: %s", data)
	}
}

func TestReadPathsAndRanges(t *testing.T) {
	c := budgetConfig(t)
	call := reviewClient(t, c)
	link := filepath.Join(c.Root, "escape")
	if err := os.Symlink("../outside", link); err != nil {
		t.Log(err)
	}
	paths := map[string]string{"missing.txt": "not found", "../outside": "outside the project root", filepath.Join(filepath.Dir(c.Root), "outside"): "outside the project root"}
	if _, err := os.Lstat(link); err == nil {
		paths["escape"] = "outside the project root"
	}
	locked := filepath.Join(c.Root, "locked.txt")
	if err := os.WriteFile(locked, []byte("private"), 0); err != nil {
		t.Fatal(err)
	}
	if b, err := os.Open(locked); err != nil {
		paths["locked.txt"] = "permission denied"
	} else {
		b.Close()
	}
	for path, why := range paths {
		for _, a := range []map[string]any{{"op": "read", "path": path}, {"op": "read", "path": path, "start_line": 1, "end_line": 1}, {"op": "select", "path": path, "start_line": 1, "end_line": 1}} {
			out, failed := call(a)
			if !failed || !strings.Contains(out, fmt.Sprintf("%q", path)) || !strings.Contains(out, why) || strings.Contains(out, "statat") {
				t.Errorf("%v: %q", a, out)
			}
		}
	}
	for i := 1; i <= 20; i++ {
		start := 200 - i + 1
		got, failed := call(map[string]any{"op": "read", "path": "big.txt", "start_line": start, "end_line": 200 + i*40})
		next, ok := offeredCall(t, got)
		want := map[string]any{"op": "read", "path": "big.txt", "start_line": float64(start), "end_line": float64(200)}
		if !failed || !ok || !reflect.DeepEqual(next, want) || !strings.Contains(got, "200 lines") {
			t.Fatalf("unexpected EOF repair %q", got)
		}
		if text, bad := call(next); bad || !strings.HasSuffix(text, "200: row-200.\n") {
			t.Fatalf("bad repair %s", text)
		}
	}
}

func TestReadBudgetPages(t *testing.T) {
	c := budgetConfig(t)
	big := strings.Repeat("λambda\n", 50000)
	writeFiles(t, c.Root, map[string]string{"all.txt": big, "very.txt": "head\n" + strings.Repeat("x", 300000) + "\nend"})
	c.Limits.Lines = 200
	c.Limits.Chars = 24000
	for _, profile := range []string{"default", "focus", "inspect"} {
		c.InspectTools = profile != "default"
		c.Focus = profile == "focus"
		call := reviewClient(t, c)
		for _, a := range []map[string]any{
			{"op": "read", "path": "all.txt"},
			{"op": "read", "path": "all.txt", "start_line": 150, "end_line": 449},
		} {
			text, failed := call(a)
			first, ok := offeredCall(t, text)
			if !failed || !ok {
				t.Errorf("%s: %v: %q", profile, a, text)
				continue
			}
			from, to := 1, 50000
			if a["start_line"] != nil {
				from, to = 150, 449
			}
			if first["op"] == "select" {
				if got := followPages(t, call, first); strings.Count(got, "λambda") != to-from+1 {
					t.Fatal("selection incomplete")
				}
				continue
			}
			if first["op"] != "read" || first["start_line"] != float64(from) {
				t.Fatalf("bad page %s", text)
			}
			step := int(first["end_line"].(float64)) - from + 1
			for start := from; start <= to; start += step {
				end := min(start+step-1, to)
				first["start_line"], first["end_line"] = start, end
				body, bad := call(first)
				if bad {
					t.Fatalf("page %v: %s", first, body)
				}
				for i := start; i <= end; i++ {
					var ok bool
					body, ok = strings.CutPrefix(body, fmt.Sprintf("%d: λambda\n", i))
					if !ok {
						t.Fatalf("missing line %d", i)
					}
				}
				if body != "" {
					t.Fatal("extra lines")
				}
			}
		}
		for _, a := range []map[string]any{{"op": "read", "path": "very.txt"}, {"op": "read", "path": "very.txt", "start_line": 2, "end_line": 2}} {
			text, failed := call(a)
			if _, ok := offeredCall(t, text); !failed || ok || !strings.Contains(strings.ToLower(text), "line 2") || strings.Contains(text, "--max") {
				t.Errorf("%s: %q", profile, text)
			}
		}
	}
}

func TestSchemaKeepsOptionalNulls(t *testing.T) {
	c := budgetConfig(t)
	call := reviewClient(t, c)
	for _, args := range []map[string]any{
		{"op": "read", "path": "small.txt", "args": nil, "files": nil, "context": nil, "strip_noise": nil, "start_line": nil, "end_line": nil},
		{"op": "batch", "files": []any{map[string]any{"path": "small.txt", "context": nil, "since": nil, "start_line": nil, "end_line": nil}}},
	} {
		if got, failed := call(args); failed || !strings.Contains(got, "one") {
			t.Error(got)
		}
	}
}
