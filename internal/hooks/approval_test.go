package hooks

import (
	"encoding/json"
	"testing"
)

// The Copilot hook must never carry a permission decision: the agent applies
// its own permission flow to the rewritten command.
func TestCopilotReplyCarriesNoPermissionDecision(t *testing.T) {
	got := Output("copilot", "tokensaver run make", map[string]any{"command": "make"})
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["permissionDecision"]; ok {
		t.Fatalf("copilot reply approves the command: %s", got)
	}
	for _, key := range []string{"updatedInput", "modifiedArgs"} {
		updated, ok := body[key].(map[string]any)
		if !ok || updated["command"] != "tokensaver run make" {
			t.Fatalf("%s lost the rewrite: %s", key, got)
		}
	}
}

// Gemini requires a JSON document on every path, but the no-op document is
// empty: no decision, no approval.
func TestGeminiNoRewriteBodyIsAMinimalNoOp(t *testing.T) {
	got := NoRewriteOutput("gemini")
	if got == nil {
		t.Fatal("gemini requires a JSON document on every path")
	}
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Fatalf("gemini no-op must be an empty object, got %s", got)
	}
}

// The Gemini rewrite body carries the edit and no decision field.
func TestGeminiRewriteBodyHasNoDecision(t *testing.T) {
	got := Output("gemini", "tokensaver run make", map[string]any{"command": "make"})
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["decision"]; ok {
		t.Fatalf("gemini reply carries a decision: %s", got)
	}
	inner, ok := body["hookSpecificOutput"].(map[string]any)
	if !ok {
		t.Fatalf("no hookSpecificOutput: %s", got)
	}
	if inner["tool_input"].(map[string]any)["command"] != "tokensaver run make" {
		t.Fatalf("edit lost: %s", got)
	}
}

// Detection of our own entries covers every agent with a hook adapter.
func TestIsTokensaverHookCoversEveryAgent(t *testing.T) {
	for _, agent := range []string{"claude", "codex", "vibe", "gemini", "cursor", "copilot"} {
		if !isTokensaverHook(`"/opt/ts/tokensaver" hook ` + agent) {
			t.Errorf("hook %s not recognized as ours", agent)
		}
	}
}

func TestBashRuleMatchesColonForms(t *testing.T) {
	for _, c := range []struct {
		rule, command string
		want          bool
	}{
		{"Bash(echo hello:world)", "echo hello:world", true},
		{"Bash(echo hello:world)", "echo hello:world --flag", true},
		{"Bash(echo hello:world)", "echo hello", false},
		{"Bash(echo hello:world)", "echo hell", false},
		{"Bash(git push:*)", "git push", true},
		{"Bash(git push:*)", "git push origin main", true},
		{"Bash(git push *)", "git push origin main", true},
		{"Bash(git push *)", "git push", true},
		{"Bash(npm test)", "npm test", true},
		{"Bash(npm test)", "npm test --watch", true},
		{"Bash(npm test)", "npm run test", false},
		{"WebFetch(domain:example.com)", "curl example.com", false},
		{"Bash()", "echo x", false},
	} {
		if got := bashRuleMatches(c.rule, c.command); got != c.want {
			t.Errorf("%q vs %q: got %v, want %v", c.rule, c.command, got, c.want)
		}
	}
}
