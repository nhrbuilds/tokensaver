package dialect

import (
	"strings"
	"testing"
)

func TestNormalizeAnthropicPreservesRawJSON(t *testing.T) {
	input := `{
  "model": "test",
  "messages": [
    {"role":"assistant","content":[{"type":"tool_use","id":"tu1","name":"Bash"}]},
    {"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":"a\u001b[31m\n\n\nb"}]}
  ],
  "cache_control": {"type":"ephemeral"}
}`
	want := strings.Replace(input, `"a\u001b[31m\n\n\nb"`, `"a\n\n\nb"`, 1)
	got, changed := Normalize("anthropic", []byte(input))
	if !changed || string(got) != want {
		t.Fatalf("changed=%v\ngot:\n%s\nwant:\n%s", changed, got, want)
	}
	if len(got) >= len(input) {
		t.Fatal("normalization increased request size")
	}
	if !strings.Contains(string(got), `"cache_control": {"type":"ephemeral"}`) {
		t.Fatal("cache metadata or surrounding bytes changed")
	}
	again, changed := Normalize("anthropic", got)
	if changed || string(again) != string(got) {
		t.Fatal("normalization is not idempotent")
	}
}

func TestNormalizeOpenAI(t *testing.T) {
	input := `{"model":"test","messages":[{"role":"assistant","tool_calls":[{"id":"tc1","function":{"name":"Bash"}}]},{"role":"tool","tool_call_id":"tc1","content":"x\u001b[32m\n\n\ny"}]}`
	want := strings.Replace(input, `"x\u001b[32m\n\n\ny"`, `"x\n\n\ny"`, 1)
	got, changed := Normalize("openai", []byte(input))
	if !changed || string(got) != want {
		t.Fatalf("changed=%v got %s want %s", changed, got, want)
	}
}

func TestNormalizeExcludesFileTools(t *testing.T) {
	tests := []struct {
		name     string
		provider string
		input    string
		old      string
		new      string
	}{
		{
			name:     "anthropic",
			provider: "anthropic",
			input:    `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"r1","name":"Read"},{"type":"tool_use","id":"b1","name":"Bash"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"r1","content":"a\u001b[31m\n\n\nb"},{"type":"tool_result","tool_use_id":"b1","content":"c\u001b[32m\n\n\nd"}]}]}`,
			old:      `"c\u001b[32m\n\n\nd"`,
			new:      `"c\n\n\nd"`,
		},
		{
			name:     "openai",
			provider: "openai",
			input:    `{"messages":[{"role":"assistant","tool_calls":[{"id":"r1","function":{"name":"Read"}},{"id":"b1","function":{"name":"Bash"}}]},{"role":"tool","tool_call_id":"r1","content":"a\u001b[31m\n\n\nb"},{"role":"tool","tool_call_id":"b1","content":"c\u001b[32m\n\n\nd"}]}`,
			old:      `"c\u001b[32m\n\n\nd"`,
			new:      `"c\n\n\nd"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, changed := Normalize(tt.provider, []byte(tt.input))
			want := strings.Replace(tt.input, tt.old, tt.new, 1)
			if !changed || string(got) != want {
				t.Fatalf("changed=%v\ngot %s\nwant %s", changed, got, want)
			}
			if !strings.Contains(string(got), `a\u001b[31m`) {
				t.Fatal("Read tool result was modified")
			}
		})
	}
}

func TestNormalizeSkipsMissingAndAmbiguousToolIDs(t *testing.T) {
	for _, input := range []string{
		`{"messages":[{"role":"user","content":[{"type":"tool_result","content":"a\u001b[31m\n\n\nb"}]}]}`,
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"x","name":"Read"},{"type":"tool_use","id":"x","name":"Bash"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"a\u001b[31m\n\n\nb"}]}]}`,
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"x","name":""}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"a\u001b[31m\n\n\nb"}]}]}`,
		`{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"x","name":"ReadFile"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"a\u001b[31m\n\n\nb"}]}]}`,
	} {
		got, changed := Normalize("anthropic", []byte(input))
		if changed || string(got) != input {
			t.Fatalf("ambiguous tool result was transformed: %s", got)
		}
	}
}

func TestNormalizeRejectsInvalidUTF8(t *testing.T) {
	input := append([]byte(`{"model":"`), 0xff)
	input = append(input, []byte(`"}`)...)
	got, changed := Normalize("anthropic", input)
	if changed || string(got) != string(input) {
		t.Fatal("invalid UTF-8 was transformed")
	}
}

func TestNormalizeFallsBackForInvalidOrDeepJSON(t *testing.T) {
	for _, input := range []string{`{"messages":`, strings.Repeat("[", 200) + strings.Repeat("]", 200)} {
		got, changed := Normalize("anthropic", []byte(input))
		if changed || string(got) != input {
			t.Fatalf("invalid input was transformed: changed=%v", changed)
		}
	}
}

func TestNormalizeMeasuredUsesDecodedChangedText(t *testing.T) {
	// Re-encoding the escaped letter and slash saves extra bytes on the
	// wire. They are already single characters in the decoded tool text.
	const body = `{
	    "model" : "unchanged",
	    "messages" : [
	      {"role":"assistant", "tool_calls":[{"id":"q","function":{"name":"shell"}}]},
	      {"role":"tool","tool_call_id":"q", "content":[
	        {"type":"text", "text":"\u001b[35m\u0061\/\n "},
	        {"type":"text", "text":"unchanged output"},
	        {"type":"text", "text":"東京\u001b[0m"}
	      ]}
	    ]
	}`
	out, sizes := NormalizeMeasured("openai", []byte(body))
	want := ToolBytes{
		Original: int64(len("\x1b[35ma/\n 東京\x1b[0m")),
		Returned: int64(len("a/\n 東京")),
	}
	if sizes != want {
		t.Fatalf("got %+v, want %+v", sizes, want)
	}
	if len(body)-len(out) <= int(want.Original-want.Returned) {
		t.Fatal("fixture did not exercise JSON re-encoding")
	}
	if _, sizes := NormalizeMeasured("openai", out); sizes != (ToolBytes{}) {
		t.Fatalf("counted an unchanged request twice: %+v", sizes)
	}
}
