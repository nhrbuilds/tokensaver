package server

import (
	"strings"
	"testing"
	"time"

	"tokensaver/internal/condense"
)

func TestCorrectnessMalformedInputsRefused(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "one\n"})
	c := Config{Root: root, InspectTools: true, Shell: true, Timeout: 5 * time.Second, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	cases := []struct {
		name string
		args map[string]any
		want []string
	}{
		{"wrong path type", map[string]any{"op": "read", "path": 123}, []string{"path", "string"}},
		{"wrong context type", map[string]any{"op": "read", "path": "a.txt", "context": "two"}, []string{"context", "integer"}},
		{"wrong args type", map[string]any{"op": "select", "path": "a.txt", "args": "needle"}, []string{"args", "array"}},
		{"wrong files type", map[string]any{"op": "batch", "files": "a.txt"}, []string{"files", "array"}},
		{"wrong max_chars type", map[string]any{"op": "read", "path": "a.txt", "max_chars": true}, []string{"max_chars", "integer"}},
		{"unknown op", map[string]any{"op": "frobnicate"}, []string{"frobnicate", "read"}},
		{"unknown field", map[string]any{"op": "read", "path": "a.txt", "extra": 1}, []string{"extra"}},
		{"empty arguments", map[string]any{}, []string{"op"}},
		{"empty op string", map[string]any{"op": ""}, []string{"op"}},
		{"null op", map[string]any{"op": nil}, []string{"op", "null"}},
		{"null path", map[string]any{"op": "read", "path": nil}, []string{"path", "null"}},
		{"missing read path", map[string]any{"op": "read"}, []string{"path is required"}},
		{"empty read path", map[string]any{"op": "read", "path": ""}, []string{"path is required"}},
		{"missing select path", map[string]any{"op": "select"}, []string{"select"}},
		{"empty select args", map[string]any{"op": "select", "path": "a.txt", "args": []string{}}, []string{"select"}},
		{"empty batch", map[string]any{"op": "batch", "files": []any{}}, []string{"files"}},
		{"missing batch files", map[string]any{"op": "batch"}, []string{"files"}},
		{"null files", map[string]any{"op": "batch", "files": nil}, []string{"files"}},
		{"shell empty command", map[string]any{"op": "shell", "command": ""}, []string{"command"}},
		{"context on shell", map[string]any{"op": "shell", "command": "true", "context": 1}, []string{"context"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, failed, err := correctnessCall(t.Context(), cl, tc.args)
			if err != nil {
				t.Fatalf("protocol error: %v", err)
			}
			if !failed {
				t.Fatalf("accepted malformed input: %q", text)
			}
			low := strings.ToLower(text)
			for _, want := range tc.want {
				if !strings.Contains(low, strings.ToLower(want)) {
					t.Errorf("refusal %q does not name %q", text, want)
				}
			}
			if strings.Contains(low, "panic") || strings.Contains(low, "goroutine") {
				t.Errorf("refusal looks like a panic: %q", text)
			}
		})
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt"})
	if err != nil || failed || out != "one\n" {
		t.Fatalf("server unusable after malformed inputs: %q %v %v", out, failed, err)
	}
}

func TestCorrectnessOversizedArgumentsRefused(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "one\n"})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	long := strings.Repeat("a", 100000)
	for _, args := range []map[string]any{
		{"op": "read", "path": long},
		{"op": "select", "path": long, "match": "one"},
		{"op": "batch", "files": []map[string]any{{"path": long}}},
	} {
		text, failed, err := correctnessCall(t.Context(), cl, args)
		if err != nil {
			t.Fatalf("%v: protocol error: %v", args["op"], err)
		}
		if !failed {
			t.Fatalf("%v accepted an oversized path", args["op"])
		}
		if len(text) > 1024 {
			t.Errorf("%v oversized path refusal is unbounded: %d bytes", args["op"], len(text))
		}
		if !strings.Contains(strings.ToLower(text), "too long") || !strings.Contains(text, "4096") {
			t.Errorf("%v refusal does not name the limit: %q", args["op"], text)
		}
	}
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "select", "path": "a.txt", "match": strings.Repeat("z", 100000)})
	if err != nil || !failed || len(text) > 1024 || !strings.Contains(text, "512") {
		t.Errorf("oversized literal refusal = %q (failed=%v err=%v)", text, failed, err)
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt"})
	if err != nil || failed || out != "one\n" {
		t.Fatalf("server unusable after oversized arguments: %q %v %v", out, failed, err)
	}
}

func TestCorrectnessDeeplyNestedArgumentsRefused(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "one\n"})
	c := Config{Root: root, InspectTools: true, Limits: condense.Limits{Chars: 8000, Lines: 200}}
	cl := correctnessSession(t, c)
	var nested any = "x"
	for range 700 {
		nested = []any{nested}
	}
	text, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt", "args": nested})
	if err != nil {
		t.Fatalf("protocol error: %v", err)
	}
	if !failed {
		t.Fatalf("accepted deeply nested arguments: %.100q", text)
	}
	if len(text) > 8192 {
		t.Errorf("deep nesting refusal is unbounded: %d bytes", len(text))
	}
	if !strings.Contains(text, "args") {
		t.Errorf("deep nesting refusal does not name the field: %.200q", text)
	}
	out, failed, err := correctnessCall(t.Context(), cl, map[string]any{"op": "read", "path": "a.txt"})
	if err != nil || failed || out != "one\n" {
		t.Fatalf("server unusable after deep nesting: %q %v %v", out, failed, err)
	}
}
