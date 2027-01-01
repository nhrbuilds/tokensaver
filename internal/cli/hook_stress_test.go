package cli

import (
	"os"
	"strings"
	"testing"
)

// setStdin replaces os.Stdin with a pipe holding data for the duration of
// fn, the way the hook reads it in production. The write runs in a
// goroutine because payloads larger than the pipe buffer would block
// until the reader consumes them — and the hook stops reading at 1 MiB.
func setStdin(t *testing.T, data string, fn func()) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		w.WriteString(data)
		w.Close()
	}()
	old := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = old
		r.Close()
	}()
	fn()
}

// The hook is fed by an agent's stdin: it must survive garbage, empty
// input and oversized payloads on exit 0 with no output, every time.
func TestStressHookHostileStdin(t *testing.T) {
	tempProject(t)
	cases := []struct {
		name string
		data string
	}{
		{"empty", ""},
		{"garbage", "\x00\x01\x02\xff\xfe not json {\n"},
		{"truncated json", `{"tool_name":"Bash","tool_input":{"command":"git sta`},
		{"wrong shape", `{"event":"SomethingElse"}`},
		{"no command field", `{"tool_name":"Bash","tool_input":{}}`},
		{"command empty", `{"tool_name":"Bash","tool_input":{"command":""}}`},
		{"deeply nested", `{"tool_input":{"command":"` + strings.Repeat("[", 10000) + `git status` + strings.Repeat("]", 10000) + `"}}`},
		{"unicode command", `{"tool_name":"Bash","tool_input":{"command":"git status # コメント 😀"}}`},
		{"kill switch payload", `{"tool_name":"Bash","tool_input":{"command":"git status"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "kill switch payload" {
				t.Setenv("TOKENSAVER_HOOK", "off")
			} else {
				t.Setenv("TOKENSAVER_HOOK", "")
			}
			t.Setenv("TOKENSAVER_HOOK_EXCLUDE", "")
			var out string
			setStdin(t, tc.data, func() {
				out = captureOutput(t, func() {
					if err := hookCommand([]string{"claude"}); err != nil {
						t.Fatalf("hook must always exit 0-style, got %v", err)
					}
				})
			})
			if tc.name == "unicode command" {
				// This one rewrites and must keep the comment bytes.
				if !strings.Contains(out, "git status # コメント 😀") {
					t.Fatalf("unicode command mangled: %q", out)
				}
				return
			}
			if strings.Contains(out, "permissionDecision") && tc.name != "kill switch payload" {
				t.Fatalf("claude output must never decide permissions: %q", out)
			}
			if tc.name != "unicode command" && strings.TrimSpace(out) != "" {
				t.Fatalf("expected silent failure, got %q", out)
			}
		})
	}
}

func TestStressHookOversizedStdin(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_HOOK", "")
	t.Setenv("TOKENSAVER_HOOK_EXCLUDE", "")
	// 2 MiB of valid JSON prefix cut off mid-string: past the 1 MiB cap
	// the payload cannot parse, so the hook stays silent.
	payload := `{"tool_name":"Bash","tool_input":{"command":"git status # ` + strings.Repeat("x", 2<<20) + `"}}`
	var out string
	setStdin(t, payload, func() {
		out = captureOutput(t, func() {
			if err := hookCommand([]string{"claude"}); err != nil {
				t.Fatalf("hook must not fail, got %v", err)
			}
		})
	})
	if strings.TrimSpace(out) != "" {
		t.Fatalf("oversized payload must stay silent, got %d bytes", len(out))
	}
}
