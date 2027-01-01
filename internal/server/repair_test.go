package server

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"
)

var repairOps = []string{"read", "batch", "locate", "select", "except", "pack", "symbols", "refs", "brief", "shell"}

func repaired(t *testing.T, call string) (string, bool) {
	t.Helper()
	got := string(repairArguments(json.RawMessage(call), repairOps, false))
	return got, got != call
}

func sameJSON(t *testing.T, got, want string) bool {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	return reflect.DeepEqual(g, w)
}

func TestRepairArguments(t *testing.T) {
	for call, want := range map[string]string{
		`{"op":"SELECT","file":"a","match":["x","y"]}`:                          `{"op":"select","path":"a","args":["x","y"]}`,
		`{"path":"a","match":["x","y"],"context":"1"}`:                          `{"op":"select","path":"a","args":["x","y"],"context":1}`,
		`{"op":"read","path":"a","lines":"007-9"}`:                              `{"op":"read","path":"a","start_line":7,"end_line":9}`,
		`{"op":"locate","match":"x","args":["y","x","y"]}`:                      `{"op":"locate","args":["x","y"]}`,
		`{"op":"select","name":"columns","path":"a","match":"x","args":["y"]}`:  `{"op":"select","name":"columns","path":"a","args":["x","y"]}`,
		`{"op":"batch","path":"a","files":[{"file":"a","match":"x"},{}]}`:       `{"op":"batch","files":[{"path":"a","match":"x"},{"path":"a"}]}`,
		`{"op":"shell","command":"ls","timeout":"5"}`:                           `{"op":"shell","command":"ls","timeout":5}`,
		`{"op":"select","files":[{"path":"a","args":["x"],"context":"2"},"b"]}`: `{"op":"select","files":[{"path":"a","match":"x","context":2},{"path":"b"}]}`,
	} {
		if got, _ := repaired(t, call); !sameJSON(t, got, want) {
			t.Errorf("%s: got %s, want %s", call, got, want)
		}
	}
}

// A call with two readings, or none, keeps its bytes.
func TestRepairLeavesAmbiguousCalls(t *testing.T) {
	for _, call := range []string{
		``, `null`, `[]`, `{`, `{}`,
		`{"op":7,"file":"a"}`,
		`{"op":"Reed","file":"a"}`,
		`{"op":"","path":"a"}`,
		`{"op":"Read","path":"a","file":"b"}`,
		`{"op":"read","file":"a","paths":["a"]}`,
		`{"op":"read","file":""}`,
		`{"op":"read","paths":[]}`,
		`{"op":"symbols","file":"a","name":"x"}`,
		`{"op":"shell","command":"ls","file":"a"}`,
		`{"op":"symbols","pattern":"x"}`,
		`{"op":"symbols","match":["x"]}`,
		`{"op":"read","path":"a","pattern":"a.b"}`,
		`{"op":"except","path":"a","pattern":"x"}`,
		`{"op":"read","path":"a","lines":"1-"}`,
		`{"op":"read","path":"a","lines":"1-2-3"}`,
		`{"op":"read","path":"a","start":1,"lines":"1-2"}`,
		`{"op":"read","path":"a","start_line":"-1"}`,
		`{"op":"read","path":"a","start_line":"99999999999999999999"}`,
		`{"op":"read","path":"a","match":["x",""]}`,
		`{"op":"read","path":"a","match":["x",null]}`,
		`{"op":"read","path":"a","match":["x","y"],"name":"n"}`,
		`{"op":"select","path":"a","name":"changes","match":"x","args":["f"]}`,
		`{"op":"select","path":"a","name":"values","match":["x","y"]}`,
		`{"op":"select","path":"a","match":["1","2","3","4","5","6","7","8","9"]}`,
		`{"op":"batch","file":"a","files":[{"path":"b"}]}`,
		`{"op":"batch","file":"a"}`,
		`{"op":"batch","files":[{}]}`,
		`{"op":"batch","files":[7]}`,
		`{"op":"select","files":[{"path":"a","args":["x"],"start_line":1,"end_line":2}]}`,
		`{"op":"batch","files":[{"path":"a","args":["x"],"max_lines":2}]}`,
		`{"op":"batch","files":[{"path":"a","args":["1","2","3","4","5","6","7","8","9","10","11","12","13","14","15","16","17"]}]}`,
	} {
		if got, changed := repaired(t, call); changed {
			t.Errorf("%s: rewritten to %s", call, got)
		}
	}
}

// Validates: Requirements 2.1, 3.1
//
// For random canonical calls the repair step keeps the bytes, and every variant
// of a call rewrites to that call.
func TestRepairVariantsOfRandomCalls(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	words := []string{"Total", "Limit", "return x", "a_b", "é"}
	for range 500 {
		path := words[rng.IntN(len(words))] + ".go"
		first, span := 1+rng.IntN(50), rng.IntN(20)
		x := words[rng.IntN(len(words))]
		y := x + "2"
		ranged := map[string]any{"op": "read", "path": path, "start_line": first, "end_line": first + span}
		hit := map[string]any{"op": "read", "path": path, "match": x, "context": span}
		many := map[string]any{"op": "select", "path": path, "args": []string{x, y}}
		variant := func(base map[string]any, drop []string, add map[string]any) {
			t.Helper()
			v := maps.Clone(base)
			for _, key := range drop {
				delete(v, key)
			}
			maps.Copy(v, add)
			want, _ := json.Marshal(base)
			call, _ := json.Marshal(v)
			if got, changed := repaired(t, string(want)); changed {
				t.Fatalf("canonical %s rewritten to %s", want, got)
			}
			if got, _ := repaired(t, string(call)); !sameJSON(t, got, string(want)) {
				t.Fatalf("%s: got %s, want %s", call, got, want)
			}
		}
		a, b := strconv.Itoa(first), strconv.Itoa(first+span)
		variant(ranged, []string{"op"}, nil)
		variant(ranged, []string{"path"}, map[string]any{"file": path})
		variant(ranged, []string{"path"}, map[string]any{"paths": []string{path}})
		variant(ranged, []string{"start_line", "end_line"}, map[string]any{"start": a, "end": b})
		variant(ranged, []string{"start_line", "end_line"}, map[string]any{"lines": a + "-" + b})
		variant(ranged, []string{"start_line"}, map[string]any{"start_line": a})
		variant(hit, []string{"match"}, map[string]any{"match": []string{x}})
		variant(hit, []string{"match"}, map[string]any{"pattern": x})
		variant(hit, []string{"context"}, map[string]any{"context": strconv.Itoa(span)})
		variant(many, []string{"args"}, map[string]any{"match": []string{x, y}})
		variant(many, []string{"args"}, map[string]any{"match": x, "args": []string{y, x}})
	}
}
