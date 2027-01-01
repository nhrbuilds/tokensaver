package server

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/quick"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

const refusedApp = "package app\n\n// Limit caps Total.\nconst Limit = 10\n\n// Total adds.\nfunc Total(a, b int) int { return min(a+b, Limit) }\n"

func refusalServer(t *testing.T, profile string) (func(map[string]any) (string, bool), string) {
	t.Helper()
	analyticsHome(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "proj")
	writeFiles(t, parent, map[string]string{"outside.txt": "outside\n"})
	writeFiles(t, root, map[string]string{
		"app.go":      refusedApp,
		"data.json":   "{\"limits\":{\"max\":10},\"a.b\":1,\"a\":{\"b\":2}}\n",
		"sub/deep.go": "package sub\n\nconst Deep = 1\n",
		"x/twin.go":   "package x\n",
		"y/twin.go":   "package y\n",
		"secret.json": "{\"password\":\"sample-value-for-unit-test\"}\n",
	})
	c := Config{Root: root, InspectTools: true, Focus: profile == "focus",
		Store: cache.Store{Dir: filepath.Join(t.TempDir(), "cache")}, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	return reviewClient(t, c), root
}

// offeredCall decodes the single replacement call printed in a refusal.
func offeredCall(t *testing.T, text string) (map[string]any, bool) {
	t.Helper()
	start := strings.Index(text, `{"op":`)
	if start < 0 {
		return nil, false
	}
	var next map[string]any
	if err := json.NewDecoder(strings.NewReader(text[start:])).Decode(&next); err != nil {
		t.Fatalf("replacement does not parse: %v in %q", err, text)
	}
	return next, true
}

// Validates: Requirements 2.2, 2.3, 2.5
func TestRefusedCallsOfferAWorkingReplacement(t *testing.T) {
	cases := []struct {
		name, call, want string
		inspectOnly      bool
		lines            []string // text the replacement's result must hold
	}{
		{"past EOF", `{"op":"read","path":"app.go","start_line":1,"end_line":100}`, `{"op":"read","path":"app.go","start_line":1,"end_line":7}`, false, []string{"1: package app", "7: func Total"}},
		{"line zero", `{"op":"read","path":"app.go","start_line":0,"end_line":3}`, `{"op":"read","path":"app.go","start_line":1,"end_line":3}`, false, []string{"1: package", "3: // Limit"}},
		{"start only", `{"op":"read","path":"app.go","start_line":6}`, `{"op":"read","path":"app.go","start_line":6,"end_line":7}`, false, []string{"6: // Total", "7: func"}},
		{"end only", `{"op":"read","path":"app.go","end_line":2}`, `{"op":"read","path":"app.go","start_line":1,"end_line":2}`, false, []string{"1: package"}},
		{"select past EOF", `{"op":"select","path":"app.go","start_line":6,"end_line":99}`, `{"op":"select","path":"app.go","start_line":6,"end_line":7}`, false, []string{"// Total adds", "func Total"}},
		{"context without match", `{"op":"read","path":"app.go","context":2}`, `{"op":"read","path":"app.go"}`, false, []string{"package app"}},
		{"match with range", `{"op":"read","path":"app.go","match":"package","start_line":6,"end_line":7}`, `{"op":"select","path":"app.go","match":"package","start_line":6,"end_line":7}`, false, []string{"package app", "// Total adds", "func Total"}},
		{"path with lines", `{"op":"read","path":"app.go:6-7"}`, `{"op":"read","path":"app.go","start_line":6,"end_line":7}`, false, []string{"6: // Total", "7: func"}},
		{"root style path", `{"op":"read","path":"/app.go"}`, `{"op":"read","path":"app.go"}`, false, []string{"package app"}},
		{"bare name", `{"op":"read","path":"deep.go"}`, `{"op":"read","path":"sub/deep.go"}`, false, []string{"const Deep"}},
		{"json pointer", `{"op":"json","path":"data.json","args":["limits.max"]}`, `{"op":"json","path":"data.json","args":["/limits/max"]}`, true, []string{"10"}},
		{"locate name", `{"op":"locate","match":"Total","name":"count"}`, `{"op":"locate","match":"Total","name":"counts"}`, false, []string{"app.go"}},
		{"select name", `{"op":"select","path":"app.go","match":"Total","name":"column","context":8}`, `{"op":"select","path":"app.go","match":"Total","name":"columns","context":8}`, false, []string{"Total"}},
		{"locate on file", `{"op":"locate","path":"app.go","match":"Total"}`, `{"op":"read","path":"app.go","match":"Total"}`, false, []string{"6: // Total", "7: func Total"}},
		{"locate on file, literals", `{"op":"locate","path":"app.go","args":["package","Total"]}`, `{"op":"select","path":"app.go","args":["package","Total"]}`, false, []string{"package app", "// Total adds", "func Total"}},
		{"args as string", `{"op":"select","path":"app.go","args":"Total"}`, `{"op":"select","path":"app.go","args":["Total"]}`, false, []string{"func Total"}},
		{"null match", `{"op":"read","path":"app.go","match":null}`, `{"op":"read","path":"app.go"}`, false, []string{"package app"}},
		{"bool as string", `{"op":"select","path":"app.go","match":"Total","source":"false"}`, `{"op":"select","path":"app.go","match":"Total","source":false}`, true, []string{"func Total"}},
		{"two paths", `{"op":"read","paths":["app.go","sub/deep.go"]}`, `{"op":"batch","files":[{"path":"app.go"},{"path":"sub/deep.go"}]}`, true, []string{"package app", "const Deep"}},
		{"no op, literals", `{"path":"app.go","args":["Total"]}`, `{"op":"select","path":"app.go","args":["Total"]}`, false, []string{"func Total"}},
		{"no op, no path", `{"match":"Deep"}`, `{"op":"locate","match":"Deep"}`, false, []string{"deep.go"}},
		{"batch entry past EOF", `{"op":"batch","files":[{"path":"app.go","start_line":7,"end_line":9}]}`, `{"op":"batch","files":[{"path":"app.go","start_line":7,"end_line":7}]}`, true, []string{"func Total"}},
	}
	for _, profile := range []string{"inspect", "focus"} {
		t.Run(profile, func(t *testing.T) {
			call, _ := refusalServer(t, profile)
			for _, c := range cases {
				if c.inspectOnly && profile != "inspect" {
					continue
				}
				var args, want map[string]any
				if err := json.Unmarshal([]byte(c.call), &args); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(c.want), &want); err != nil {
					t.Fatal(err)
				}
				got, failed := call(args)
				next, ok := offeredCall(t, got)
				if !failed || !ok || !reflect.DeepEqual(next, want) {
					t.Errorf("%s: %q, want replacement %s", c.name, got, c.want)
					continue
				}
				if len(got) > 400 || strings.Contains(got, "validating") || strings.Contains(got, "context\":2") || strings.Count(got, `{"op":`) != 1 {
					t.Errorf("%s: message %q", c.name, got)
				}
				out, failed := call(next)
				if failed {
					t.Errorf("%s: replacement fails: %q", c.name, out)
				}
				for _, line := range c.lines {
					if !strings.Contains(out, line) {
						t.Errorf("%s: result lacks %q: %q", c.name, line, out)
					}
				}
			}
		})
	}
}

// Validates: Requirements 2.3, 2.5, 3.2, 3.3, 3.4
func TestRefusalsWithoutASafeReplacement(t *testing.T) {
	cases := []struct{ name, call, kind string }{
		{"root escape", `{"op":"read","path":"../outside.txt"}`, "denied"},
		{"escape past EOF", `{"op":"read","path":"../outside.txt","start_line":1,"end_line":9}`, "denied"},
		{"unknown field", `{"op":"read","path":"app.go","head":3}`, "arguments"},
		{"unknown op", `{"op":"grep","path":"app.go","match":"Total"}`, "arguments"},
		{"two paths conflict", `{"op":"read","path":"app.go","file":"data.json"}`, "arguments"},
		{"regex pattern", `{"op":"read","path":"app.go","pattern":"To.al"}`, "arguments"},
		{"limit not a number", `{"op":"read","path":"app.go","max_chars":"few"}`, "arguments"},
		{"start past EOF", `{"op":"read","path":"app.go","start_line":50,"end_line":60}`, "arguments"},
		{"reversed range", `{"op":"read","path":"app.go","start_line":5,"end_line":2}`, "arguments"},
		{"negative start", `{"op":"read","path":"app.go","start_line":-3,"end_line":2}`, "arguments"},
		{"two basenames", `{"op":"read","path":"twin.go"}`, "not-found"},
		{"missing", `{"op":"read","path":"gone.go"}`, "not-found"},
		{"ambiguous pointer", `{"op":"json","path":"data.json","args":["a.b"]}`, "tool"},
		{"nine literals", `{"op":"select","path":"app.go","name":"columns","args":["a","b","c","d","e","f","g","h","i"],"context":9}`, "arguments"},
		{"too wide", `{"op":"select","path":"app.go","name":"columns","match":"Total","context":5000}`, "arguments"},
		{"columns offer on a credential", `{"op":"read","path":"secret.json","match":"password","context":64}`, "arguments"},
		{"columns offer drops a range", `{"op":"select","path":"app.go","match":"Total","start_line":1,"end_line":2,"context":64}`, "arguments"},
		{"except with context", `{"op":"except","path":"app.go","match":".*Total.*","context":2}`, "arguments"},
		{"locate counts on a file", `{"op":"locate","path":"app.go","match":"Total","name":"counts"}`, "arguments"},
		{"delta since", `{"op":"read","path":"app.go","start_line":1,"end_line":100,"since":"delta"}`, "arguments"},
		{"disabled shell", `{"op":"shell","command":"true"}`, "arguments"},
	}
	for _, profile := range []string{"inspect", "focus"} {
		t.Run(profile, func(t *testing.T) {
			call, root := refusalServer(t, profile)
			for _, c := range cases {
				if profile == "focus" && c.name == "ambiguous pointer" {
					continue
				}
				var args map[string]any
				if err := json.Unmarshal([]byte(c.call), &args); err != nil {
					t.Fatal(err)
				}
				before := len(kinds(t, root))
				got, failed := call(args)
				if _, ok := offeredCall(t, got); !failed || ok {
					t.Errorf("%s: %q", c.name, got)
				}
				recorded := kinds(t, root)
				if len(recorded) != before+1 || !strings.HasSuffix(recorded[len(recorded)-1], ":"+c.kind) {
					t.Errorf("%s: recorded %v, want %s", c.name, recorded[before:], c.kind)
				}
			}
		})
	}
}

// A clamped or completed range returns every requested line that exists, and
// the offered call succeeds.
//
// Validates: Requirements 2.3, 2.5
func TestReplacementRangeCoversRequestProperty(t *testing.T) {
	analyticsHome(t)
	root := t.TempDir()
	var body strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&body, "row-%d.\n", i)
	}
	writeFiles(t, root, map[string]string{"rows.txt": body.String()})
	call := reviewClient(t, Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}})
	property := func(a, b uint8, op bool) bool {
		start := int(a % 41)
		end := 41 + int(b%80)
		name := "read"
		if op {
			name = "select"
		}
		got, failed := call(map[string]any{"op": name, "path": "rows.txt", "start_line": start, "end_line": end})
		next, ok := offeredCall(t, got)
		if !failed || !ok {
			t.Log(got)
			return false
		}
		out, failed := call(next)
		for i := max(1, start); i <= 40; i++ {
			if !strings.Contains(out, fmt.Sprintf("row-%d.", i)) {
				return false
			}
		}
		return !failed
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 60}); err != nil {
		t.Fatal(err)
	}
}
