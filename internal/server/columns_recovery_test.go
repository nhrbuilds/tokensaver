package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
)

// offer finds the recovery call a refusal embeds, if it offers one.
func offer(t *testing.T, got string) (map[string]any, bool) {
	t.Helper()
	start := strings.Index(got, `{"op":"select"`)
	if start < 0 {
		return nil, false
	}
	var next map[string]any
	if err := json.NewDecoder(strings.NewReader(got[start:])).Decode(&next); err != nil {
		t.Fatalf("recovery call does not parse: %v in %q", err, got)
	}
	return next, true
}

func offeredArgs(next map[string]any) []string {
	raw, _ := next["args"].([]any)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		out = append(out, v.(string))
	}
	return out
}

// A recovery call keeps every literal the refused request named, including
// numbers, spaces and non-ASCII text, and the width it asked for. Following
// it answers the same question the request asked.
func TestColumnsRecoveryKeepsEveryLiteral(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"config.json": strings.Join([]string{
		"{",
		`  "alpha": 1,`,
		`  "beta": 2,`,
		`  "gamma": 3,`,
		`  "123": 4,`,
		`  "8080": 5,`,
		`  "two words": 6,`,
		`  "café": 7,`,
		`  "columns": 8,`,
		`  "dup": 9`,
		"}",
	}, "\n") + "\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	cases := []struct {
		name      string
		args      map[string]any
		wantArgs  []string
		wantMatch string
		wantWidth float64
	}{
		{"several string literals", map[string]any{"op": "select", "path": "config.json", "args": []string{"alpha", "beta", "gamma"}, "context": 128}, []string{"alpha", "beta", "gamma"}, "", 128},
		{"numeric literals", map[string]any{"op": "select", "path": "config.json", "args": []string{"123", "8080"}, "context": 128}, []string{"123", "8080"}, "", 128},
		{"mixed numeric and string literals", map[string]any{"op": "select", "path": "config.json", "args": []string{"alpha", "123"}, "context": 128}, []string{"alpha", "123"}, "", 128},
		{"literal containing a space", map[string]any{"op": "select", "path": "config.json", "args": []string{"two words", "alpha"}, "context": 128}, []string{"two words", "alpha"}, "", 128},
		{"unicode literal", map[string]any{"op": "select", "path": "config.json", "args": []string{"café", "alpha"}, "context": 128}, []string{"café", "alpha"}, "", 128},
		{"duplicate literals", map[string]any{"op": "select", "name": "columns", "path": "config.json", "args": []string{"dup", "dup"}}, nil, "dup", 64},
		{"duplicate literals beside a distinct one", map[string]any{"op": "select", "name": "columns", "path": "config.json", "args": []string{"dup", "alpha", "dup"}}, []string{"dup", "alpha"}, "", 64},
		{"single literal keeps the match field", map[string]any{"op": "select", "path": "config.json", "match": "alpha", "context": 128}, nil, "alpha", 128},
		{"a literal named columns as match", map[string]any{"op": "select", "path": "config.json", "match": "columns", "context": 128}, nil, "columns", 128},
		{"a literal named columns among named args", map[string]any{"op": "select", "name": "columns", "path": "config.json", "args": []string{"columns", "alpha"}}, []string{"columns", "alpha"}, "", 64},
		{"the mode word with a match is control", map[string]any{"op": "select", "path": "config.json", "match": "alpha", "args": []string{"columns", "beta"}}, []string{"alpha", "beta"}, "", 64},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, failed := call(c.args)
			if !failed {
				t.Fatalf("expected a refusal: %q", got)
			}
			next, ok := offer(t, got)
			if !ok {
				t.Fatalf("no recovery call in %q", got)
			}
			if next["op"] != "select" || next["name"] != "columns" || next["path"] != "config.json" {
				t.Fatalf("unexpected call %v", next)
			}
			if next["context"] != c.wantWidth {
				t.Fatalf("context %v, want %v in %v", next["context"], c.wantWidth, next)
			}
			if match, _ := next["match"].(string); match != c.wantMatch {
				t.Fatalf("match %q, want %q in %v", match, c.wantMatch, next)
			}
			if gotArgs := offeredArgs(next); strings.Join(gotArgs, "\x00") != strings.Join(c.wantArgs, "\x00") {
				t.Fatalf("args %q, want %q in %v", gotArgs, c.wantArgs, next)
			}
			out, failed := call(next)
			if failed {
				t.Fatalf("offered call %v answered %q", next, out)
			}
			terms := append(append([]string(nil), c.wantArgs...), c.wantMatch)
			for _, term := range terms {
				if term != "" && !strings.Contains(out, term) {
					t.Fatalf("offered call %v lost %q: %q", next, term, out)
				}
			}
		})
	}
}

// A request one call cannot carry over gets no narrower call in its place.
func TestColumnsRecoveryOffersNoPartialCall(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	terms := []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"}
	writeFiles(t, root, map[string]string{"config.json": "{" + strings.Join(terms, ",") + "}\n"})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	for _, args := range []map[string]any{
		{"op": "select", "path": "config.json", "args": terms, "context": 128},
		{"op": "read", "path": "config.json", "match": "t1", "context": 5000},
	} {
		got, failed := call(args)
		if _, ok := offer(t, got); ok || !failed || !strings.Contains(got, noReplacement) {
			t.Errorf("%v: %q", args, got)
		}
	}
}

// No call is offered where it cannot work: profiles, file kinds, sizes,
// confinement and empty selectors all rule it out.
func TestColumnsRecoveryOffersNothingWhereNoCallCanWork(t *testing.T) {
	analyticsHome(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "proj")
	writeFiles(t, parent, map[string]string{"outside.json": "{\"x\":1}\n"})
	writeFiles(t, root, map[string]string{
		"a.json":   "{\"x\":1}\n",
		"dir/b":    "x\n",
		"big.json": "{\"x\":\"" + strings.Repeat("x", 3<<20) + "\"}\n",
	})
	limits := condense.Limits{Chars: 8000, Lines: 200}
	full := Config{Root: root, InspectTools: true, Limits: limits}
	cases := []struct {
		name string
		cfg  Config
		args map[string]any
	}{
		{"profile without inspect", Config{Root: root, Limits: limits}, map[string]any{"op": "read", "path": "a.json", "match": "x", "context": 64}},
		{"batch-only profile", Config{Root: root, InspectTools: true, BatchOnly: true, Limits: limits}, map[string]any{"op": "read", "path": "a.json", "match": "x", "context": 64}},
		{"file over the size limit", full, map[string]any{"op": "read", "path": "big.json", "match": "x", "context": 64}},
		{"directory", full, map[string]any{"op": "read", "path": "dir", "match": "x", "context": 64}},
		{"missing file", full, map[string]any{"op": "read", "path": "gone.json", "match": "x", "context": 64}},
		{"restricted path", full, map[string]any{"op": "read", "path": "../outside.json", "match": "x", "context": 64}},
		{"empty read selector", full, map[string]any{"op": "read", "path": "a.json", "context": 64}},
		{"empty select selector", full, map[string]any{"op": "select", "path": "a.json", "args": []string{""}, "context": 64}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			call := reviewClient(t, c.cfg)
			got, failed := call(c.args)
			if !failed {
				t.Fatalf("expected a refusal: %q", got)
			}
			if _, ok := offer(t, got); ok {
				t.Fatalf("a call was offered where it cannot work: %q", got)
			}
		})
	}
}
