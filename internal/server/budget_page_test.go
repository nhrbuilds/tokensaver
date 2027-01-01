package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/quick"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

func budgetConfig(t *testing.T) Config {
	t.Helper()
	analyticsHome(t)
	root := t.TempDir()
	var big, huge strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&big, "row-%d.\n", i)
	}
	for i := 1; i <= 10001; i++ {
		fmt.Fprintf(&huge, "h%d\n", i)
	}
	var orderBody strings.Builder
	for i := range 80 {
		fmt.Fprintf(&orderBody, "\tprintln(\"order %.12x\")\n", sha256.Sum256([]byte{byte(i)}))
	}
	files := map[string]string{
		"big.txt":   big.String(),
		"huge.txt":  huge.String(),
		"small.txt": "one\ntwo\n",
		"long.txt":  "head\n" + strings.Repeat("y", 3000) + " needle-long\n" + strings.Repeat("tail\n", 100),
		"queue.go":  "package example\n\nfunc processOrder() {\n" + orderBody.String() + "}\n",
	}
	for i := range 80 {
		files[fmt.Sprintf("m/f%02d.go", i)] = "package m // needle\n"
	}
	writeFiles(t, root, files)
	return Config{Root: root, InspectTools: true, NoCache: true, Limits: condense.Limits{Chars: 1000, Lines: 40}}
}

// followPages runs an offered call to "page end" and joins the page bodies.
func followPages(t *testing.T, call func(map[string]any) (string, bool), next map[string]any) string {
	t.Helper()
	var all strings.Builder
	for range 2000 {
		got, failed := call(next)
		if failed {
			t.Fatalf("offered call %v fails: %q", next, got)
		}
		head, body, _ := strings.Cut(got, "\n")
		if head == "page end" {
			return all.String() + body
		}
		if !strings.HasPrefix(head, "page:") {
			return all.String() + got
		}
		all.WriteString(body)
		next["since"] = head
	}
	t.Fatal("no page end")
	return ""
}

func rows(from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("row-%d.", i))
	}
	return out
}

const noCover = "No single call covers this selection."

func cleanBudgetMessage(t *testing.T, name, got string) {
	t.Helper()
	for _, bad := range []string{"--max", "increase", "narrow", "retry with", "try since", "for paged", "FILE", "raise"} {
		if strings.Contains(got, bad) {
			t.Errorf("%s: advice %q in %q", name, bad, got)
		}
	}
}

// Validates: Requirements 2.4, 2.5
func TestOverBudgetOffersPagedCall(t *testing.T) {
	c := budgetConfig(t)
	call := reviewClient(t, c)
	var fileNames []string
	for i := range 80 {
		fileNames = append(fileNames, fmt.Sprintf("f%02d.go", i))
	}
	cases := []struct {
		name, call, prefix string
		lines              []string
	}{
		{"whole read", `{"op":"read","path":"big.txt"}`, "over budget:", rows(1, 200)},
		{"range read", `{"op":"read","path":"big.txt","start_line":20,"end_line":150}`, "complete result exceeds output budget", rows(20, 150)},
		{"range past EOF", `{"op":"read","path":"big.txt","start_line":2,"end_line":900}`, "complete result exceeds output budget", rows(2, 200)},
		{"match read", `{"op":"read","path":"big.txt","match":"row-"}`, "", rows(1, 200)},
		{"context read", `{"op":"read","path":"big.txt","match":"row-1","context":2}`, "", rows(100, 200)},
		{"view read", `{"op":"read","path":"big.txt","since":"view"}`, "", rows(1, 200)},
		{"select range", `{"op":"select","path":"big.txt","start_line":1,"end_line":200}`, "complete result exceeds output budget", rows(1, 200)},
		{"select literals", `{"op":"select","path":"big.txt","args":["row-1","row-2"]}`, "complete result exceeds output budget", slices.Concat(rows(100, 200), rows(20, 29))},
		{"select files", `{"op":"select","files":[{"path":"big.txt","start_line":1,"end_line":100},{"path":"small.txt","match":"two"}]}`, "complete result exceeds output budget", append(rows(1, 100), "two")},
		{"except", `{"op":"except","path":"big.txt","match":"^row-7\\.$"}`, "complete result exceeds output budget", rows(8, 200)},
		{"columns", `{"op":"select","path":"big.txt","name":"columns","match":"row-","context":8}`, "complete result exceeds output budget", rows(1, 200)},
		{"batch", `{"op":"batch","files":[{"path":"big.txt","start_line":1,"end_line":30},{"path":"big.txt","start_line":100,"end_line":200},{"path":"small.txt"}]}`, "", append(append(rows(1, 30), rows(100, 200)...), "one", "two")},
		{"batch entry limit", `{"op":"batch","files":[{"path":"big.txt","max_lines":20},{"path":"small.txt"}]}`, "", append(rows(1, 200), "two")},
		{"locate", `{"op":"locate","match":"needle"}`, "complete result exceeds output budget", fileNames},
		{"brief", `{"op":"brief","task":"Explain processOrder in queue.go"}`, "", []string{"func processOrder() {", fmt.Sprintf("%.12x", sha256.Sum256([]byte{79}))}},
	}
	for _, tc := range cases {
		var args map[string]any
		if err := json.Unmarshal([]byte(tc.call), &args); err != nil {
			t.Fatal(err)
		}
		got, failed := call(args)
		next, ok := offeredCall(t, got)
		if !failed || !ok || strings.Count(got, `{"op":`) != 1 || !strings.Contains(got, tc.prefix) {
			t.Errorf("%s: %q", tc.name, got)
			continue
		}
		// A composed batch reply keeps the files that did fit.
		if tc.prefix != "" && !strings.HasPrefix(strings.TrimPrefix(got, `"big.txt": `), tc.prefix) {
			t.Errorf("%s: opening %q", tc.name, got)
		}
		cleanBudgetMessage(t, tc.name, got)
		out := followPages(t, call, next)
		for _, line := range tc.lines {
			if !strings.Contains(out, line) {
				t.Errorf("%s: pages of %v lack %q", tc.name, next, line)
				break
			}
		}
	}
}

// Validates: Requirements 2.4, 2.5
func TestOverBudgetWithoutAPagedCall(t *testing.T) {
	base := budgetConfig(t)
	batchOnly := base
	batchOnly.BatchOnly = true
	cases := []struct {
		name string
		c    Config
		call map[string]any
	}{
		{"over ceiling range", base, map[string]any{"op": "select", "path": "huge.txt", "start_line": 1, "end_line": 10001}},
		{"directory", base, map[string]any{"op": "read", "path": "m"}},
		{"batch only", batchOnly, map[string]any{"op": "batch", "files": []any{map[string]any{"path": "big.txt"}, map[string]any{"path": "small.txt"}}}},
	}
	for _, tc := range cases {
		got, failed := reviewClient(t, tc.c)(tc.call)
		if _, ok := offeredCall(t, got); ok || !failed || !strings.Contains(got, noCover) {
			t.Errorf("%s: %q", tc.name, got)
		}
		cleanBudgetMessage(t, tc.name, got)
	}
}

// Every requested line and literal hit arrives across the offered pages.
//
// Validates: Requirements 2.4, 2.5
func TestPagedReplacementCoversSelectionProperty(t *testing.T) {
	c := budgetConfig(t)
	call := reviewClient(t, c)
	property := func(a, b, pick uint8) bool {
		start := 1 + int(a)%100
		end := start + 60 + int(b)%40
		args := map[string]any{"op": "read", "path": "big.txt", "start_line": start, "end_line": end}
		want := rows(start, end)
		if pick%2 == 1 {
			literal := fmt.Sprintf("row-%d", 1+int(b)%9)
			args = map[string]any{"op": "select", "path": "big.txt", "match": literal, "context": 20}
			want = nil
			for i := 1; i <= 200; i++ {
				if strings.HasPrefix(fmt.Sprintf("row-%d.", i), literal) {
					want = append(want, rows(max(1, i-20), min(200, i+20))...)
				}
			}
		}
		got, failed := call(args)
		if !failed {
			return true
		}
		next, ok := offeredCall(t, got)
		if !ok {
			t.Log(args, got)
			return false
		}
		out := followPages(t, call, next)
		return !slices.ContainsFunc(want, func(row string) bool { return !strings.Contains(out, row) })
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 30}); err != nil {
		t.Error(err)
	}
}

// Within the budget nothing changes, and outside the MCP reply the errors keep
// their text and category.
//
// Validates: Requirements 3.1, 3.4, 3.5
func TestBudgetPreservation(t *testing.T) {
	c := budgetConfig(t)
	call := reviewClient(t, c)
	for want, args := range map[string]map[string]any{
		"one\ntwo\n":                      {"op": "read", "path": "small.txt"},
		"2: two\n":                        {"op": "read", "path": "small.txt", "start_line": 2, "end_line": 2},
		"2: two":                          {"op": "read", "path": "small.txt", "match": "two"},
		"\"small.txt\"\nL1-2\none\ntwo\n": {"op": "select", "path": "small.txt", "start_line": 1, "end_line": 2},
	} {
		if got, failed := call(args); failed || got != want {
			t.Errorf("%v: %q, want %q", args, got, want)
		}
	}
	for opening, args := range map[string]map[string]any{
		"over budget:":                          {"op": "read", "path": "big.txt"},
		"complete result exceeds output budget": {"op": "read", "path": "big.txt", "start_line": 1, "end_line": 200},
		"batch exceeds output budget":           {"op": "batch", "files": []any{map[string]any{"path": "big.txt", "start_line": 1, "end_line": 30}, map[string]any{"path": "big.txt", "start_line": 31, "end_line": 60}}},
		"brief exceeds output budget":           {"op": "brief", "task": "Explain processOrder in queue.go"},
	} {
		before := len(kinds(t, c.Root))
		got, failed := call(args)
		recorded := kinds(t, c.Root)
		if !failed || !strings.HasPrefix(strings.TrimPrefix(got, "task 1: "), opening) || len(recorded) != before+1 || !strings.HasSuffix(recorded[len(recorded)-1], ":"+analytics.KindBudget) {
			t.Errorf("%v: %q %v", args, got, recorded[before:])
		}
	}
	if got := inspect.ErrBudget.Error(); got != "complete result exceeds output budget; narrow the request or increase --max-lines and --max-chars" {
		t.Error(got)
	}
	// Callers outside MCP see the handler's own message.
	first, last := 1, 200
	_, _, err := c.condense(t.Context(), CondenseInput{Op: "select", Path: "big.txt", StartLine: &first, EndLine: &last})
	if !errors.Is(err, inspect.ErrBudget) || !strings.HasSuffix(err.Error(), inspect.ErrBudget.Error()+" (for paged select retry with since=page)") {
		t.Error(err)
	}
	r, _, err := c.Batch(t.Context(), BatchInput{Files: []ReadInput{{Path: "big.txt", StartLine: &first, EndLine: &last}}})
	if err != nil || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "--max-lines") {
		t.Error(r, err)
	}
}

// A line radius is never turned into an excerpt width in characters.
//
// Validates: Requirements 2.3, 2.5
func TestLineContextAboveLimitOffersNoColumnsCall(t *testing.T) {
	c := budgetConfig(t)
	got, failed := reviewClient(t, c)(map[string]any{"op": "read", "path": "small.txt", "match": "two", "context": 64})
	if _, ok := offeredCall(t, got); ok || !failed || !strings.Contains(got, noReplacement) || !strings.Contains(got, "counted in lines") {
		t.Error(got)
	}
}
