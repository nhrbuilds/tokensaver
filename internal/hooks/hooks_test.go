package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputClaude(t *testing.T) {
	got := Output("claude", "tokensaver run git status", map[string]any{"command": "git status"})
	want := `{"hookSpecificOutput":{"hookEventName":"PreToolUse","updatedInput":{"command":"tokensaver run git status"}}}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// Claude Code must never receive a permission decision from tokensaver.
	if strings.Contains(string(got), "permissionDecision") {
		t.Fatal("claude output contains permissionDecision")
	}
}

// Claude replaces the entire input object with updatedInput, so the reply
// must echo the arguments the hook did not change. A background command with
// a timeout must stay a background command with that timeout.
func TestOutputClaudeKeepsUnchangedFields(t *testing.T) {
	toolInput := map[string]any{
		"command":           "git status",
		"description":       "Show working tree state",
		"timeout":           float64(120000),
		"run_in_background": true,
	}
	got := Output("claude", "tokensaver run git status", toolInput)
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	updated := body["hookSpecificOutput"].(map[string]any)["updatedInput"].(map[string]any)
	if updated["command"] != "tokensaver run git status" {
		t.Fatalf("command = %v", updated["command"])
	}
	for k, want := range map[string]any{"description": "Show working tree state", "timeout": float64(120000), "run_in_background": true} {
		if updated[k] != want {
			t.Fatalf("%s = %v, want %v", k, updated[k], want)
		}
	}
	// The caller's map must not be mutated.
	if toolInput["command"] != "git status" {
		t.Fatal("the input map was mutated")
	}
}

func TestOutputCodex(t *testing.T) {
	got := Output("codex", "tokensaver run make", map[string]any{"command": "make"})
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	if body["hookSpecificOutput"].(map[string]any)["permissionDecision"] != "allow" {
		t.Fatalf("permissionDecision = %v", body["hookSpecificOutput"])
	}
	inner, ok := body["hookSpecificOutput"].(map[string]any)
	if !ok || inner["hookEventName"] != "PreToolUse" {
		t.Fatalf("hookSpecificOutput = %v", body["hookSpecificOutput"])
	}
	updated, ok := inner["updatedInput"].(map[string]any)
	if !ok || updated["command"] != "tokensaver run make" {
		t.Fatalf("updatedInput = %v", inner["updatedInput"])
	}
}

// Vibe reads a snake_case envelope: hook_specific_output.tool_input replaces
// the tool's arguments, and a missing decision defaults to allow. It must
// receive no permission decision, like Claude Code.
func TestOutputVibe(t *testing.T) {
	got := Output("vibe", "tokensaver run git status", map[string]any{"command": "git status"})
	want := `{"hook_specific_output":{"tool_input":{"command":"tokensaver run git status"}}}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	for _, banned := range []string{"decision", "permission"} {
		if strings.Contains(string(got), banned) {
			t.Fatalf("vibe output contains %q", banned)
		}
	}
}

func TestExcluded(t *testing.T) {
	cases := []struct {
		pattern string
		command string
		want    bool
	}{
		{"", "git status", false},
		{"git status", "git status", true},
		{"^curl", "curl http://x", true},
		{"^curl", "wget http://x", false},
		{"[invalid", "git status", false}, // invalid pattern excludes nothing
	}
	for _, tc := range cases {
		if got := Excluded(tc.pattern, tc.command); got != tc.want {
			t.Errorf("Excluded(%q, %q) = %v, want %v", tc.pattern, tc.command, got, tc.want)
		}
	}
}

func TestOff(t *testing.T) {
	cases := map[string]bool{
		"off": true, "OFF": true, "false": true, "0": true,
		"1": false, "on": false, "": false, "yes": false,
	}
	for value, want := range cases {
		t.Setenv("TOKENSAVER_HOOK", value)
		if got := Off(); got != want {
			t.Errorf("TOKENSAVER_HOOK=%q: Off() = %v, want %v", value, got, want)
		}
	}
}

func TestEntryAndIsOurs(t *testing.T) {
	entry := Entry("/usr/local/bin/tokensaver hook claude")
	if entry["matcher"] != "Bash" {
		t.Fatalf("matcher = %v", entry["matcher"])
	}
	if !IsOurs(entry) {
		t.Fatal("own entry not recognised")
	}
	for _, command := range []string{
		`"/opt/tokensaver/tokensaver" hook codex`,
		`/opt/tokensaver/tokensaver.exe hook claude`,
		`"C:\Program Files\tokensaver\tokensaver.exe" hook claude`,
		`'/opt/tokensaver/tokensaver' hook claude`,
		"/usr/local/bin/tokensaver hook claude --extra",
	} {
		foreign := Entry(command)
		if !IsOurs(foreign) {
			t.Errorf("%q not recognised as ours", command)
		}
	}
	for _, command := range []string{
		"tokensaver recall list",
		"echo tokensaver hook claude",
		"other tokensaver hook claude",
		"tokensaver hook claude && another-tool",
	} {
		if IsOurs(Entry(command)) {
			t.Errorf("%q must not match", command)
		}
	}
	if IsOurs(map[string]any{"matcher": "Bash"}) {
		t.Error("entry without hooks group must not match")
	}
}

func TestInstallUninstall(t *testing.T) {
	settings := map[string]any{
		"model": "sonnet",
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{"matcher": "Bash", "hooks": []any{
					map[string]any{"type": "command", "command": "/usr/bin/some-linter"},
				}},
			},
			"PostToolUse": []any{map[string]any{"matcher": "Edit"}},
		},
	}
	if !Install(settings, "/usr/local/bin/tokensaver hook claude") {
		t.Fatal("install reported no change")
	}
	// Idempotent.
	if Install(settings, "/usr/local/bin/tokensaver hook claude") {
		t.Fatal("second install changed the document")
	}
	// The foreign entry must still be there.
	pre := settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("PreToolUse has %d entries, want 2", len(pre))
	}
	if !Uninstall(settings) {
		t.Fatal("uninstall reported no change")
	}
	if Uninstall(settings) {
		t.Fatal("second uninstall changed the document")
	}
	pre = settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pre) != 1 {
		t.Fatalf("foreign PreToolUse entry lost: %d entries", len(pre))
	}
	if _, ok := settings["hooks"].(map[string]any)["PostToolUse"]; !ok {
		t.Fatal("PostToolUse group was touched")
	}
	if settings["model"] != "sonnet" {
		t.Fatal("unrelated key was touched")
	}
}

func TestUninstallCleansEmptyContainers(t *testing.T) {
	settings := map[string]any{}
	Install(settings, "/usr/local/bin/tokensaver hook codex")
	if !Uninstall(settings) {
		t.Fatal("uninstall reported no change")
	}
	if _, ok := settings["hooks"]; ok {
		t.Fatalf("empty hooks container left behind: %v", settings)
	}
	if _, ok := settings["PreToolUse"]; ok {
		t.Fatalf("empty PreToolUse container left behind: %v", settings)
	}
}

func TestUninstallNothingOurs(t *testing.T) {
	settings := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{"matcher": "Bash", "hooks": []any{
					map[string]any{"type": "command", "command": "echo hi"},
				}},
			},
		},
	}
	if Uninstall(settings) {
		t.Fatal("uninstall removed a foreign entry")
	}
}

func TestOutputGemini(t *testing.T) {
	got := Output("gemini", "tokensaver run make", map[string]any{"command": "make"})
	want := `{"hookSpecificOutput":{"tool_input":{"command":"tokensaver run make"}}}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestOutputCursor(t *testing.T) {
	got := Output("cursor", "tokensaver run make", map[string]any{"command": "make"})
	want := `{"permission":"allow","updated_input":{"command":"tokensaver run make"}}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestOutputCopilot(t *testing.T) {
	got := Output("copilot", "tokensaver run make", map[string]any{"command": "make", "timeout": float64(60000)})
	var body map[string]any
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["permissionDecision"]; ok {
		t.Fatalf("copilot must not approve: %s", got)
	}
	for _, key := range []string{"updatedInput", "modifiedArgs"} {
		updated, ok := body[key].(map[string]any)
		if !ok || updated["command"] != "tokensaver run make" || updated["timeout"] != float64(60000) {
			t.Fatalf("%s = %v", key, body[key])
		}
	}
}

func TestNoRewriteOutput(t *testing.T) {
	if got := NoRewriteOutput("gemini"); string(got) != `{}` {
		t.Fatalf("gemini: %s", got)
	}
	if got := NoRewriteOutput("cursor"); string(got) != `{}` {
		t.Fatalf("cursor: %s", got)
	}
	for _, agent := range []string{"claude", "codex", "vibe", "copilot"} {
		if got := NoRewriteOutput(agent); got != nil {
			t.Fatalf("%s must receive silence, got %s", agent, got)
		}
	}
}

func TestParsePayload(t *testing.T) {
	for _, c := range []struct {
		name, agent, data, wantCmd string
		wantOK                     bool
	}{
		{"claude shape", "claude", `{"tool_name":"Bash","tool_input":{"command":"git status"}}`, "git status", true},
		{"gemini shape", "gemini", `{"tool_name":"run_shell_command","tool_input":{"command":"make"}}`, "make", true},
		{"copilot snake", "copilot", `{"tool_name":"Bash","tool_input":{"command":"make"}}`, "make", true},
		{"copilot camel", "copilot", `{"toolName":"bash","toolArgs":"{\"command\":\"make\"}"}`, "make", true},
		{"empty command", "claude", `{"tool_input":{"command":""}}`, "", false},
		{"no input", "claude", `{}`, "", false},
		{"invalid json", "claude", `{`, "", false},
		{"copilot bad inner", "copilot", `{"toolName":"bash","toolArgs":"{"}`, "", false},
	} {
		cmd, input, ok := ParsePayload(c.agent, []byte(c.data))
		if ok != c.wantOK || cmd != c.wantCmd {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", c.name, cmd, ok, c.wantCmd, c.wantOK)
		}
		if ok && c.name == "claude shape" {
			if input["command"] != "git status" {
				t.Errorf("input not carried: %v", input)
			}
		}
	}
}

// A moved binary leaves a hook that points at a missing file. Install
// repoints the generated command for the same agent and keeps every other
// field and sibling.
func TestInstallRepairsStaleHookPath(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "tokensaver")
	if err := os.WriteFile(current, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	command := `"` + current + `" hook claude`
	linter := map[string]any{"type": "command", "command": "/usr/bin/some-linter"}
	stale := map[string]any{"type": "command", "command": `"` + filepath.Join(dir, "gone", "tokensaver") + `" hook claude`, "timeout": 5}
	other := map[string]any{"matcher": "Edit", "hooks": []any{map[string]any{"type": "command", "command": "echo edit"}}}
	settings := map[string]any{"hooks": map[string]any{"PreToolUse": []any{
		map[string]any{"matcher": "Bash", "hooks": []any{linter, stale}},
		other,
	}}}
	if !Install(settings, command) {
		t.Fatal("stale hook was not repaired")
	}
	if stale["command"] != command || stale["timeout"] != 5 {
		t.Fatalf("repaired hook = %v", stale)
	}
	if linter["command"] != "/usr/bin/some-linter" || len(other["hooks"].([]any)) != 1 {
		t.Fatal("a sibling hook was touched")
	}
	if pre := settings["hooks"].(map[string]any)["PreToolUse"].([]any); len(pre) != 2 {
		t.Fatalf("PreToolUse has %d entries, want 2", len(pre))
	}
	if Install(settings, command) {
		t.Fatal("second install changed the document")
	}
}

// Only the exact generated form is repaired. Custom arguments, another
// agent, a relative path or a working hook beside the stale one stay as
// written.
func TestInstallLeavesCustomStaleHooks(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "tokensaver")
	if err := os.WriteFile(current, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	command := `"` + current + `" hook claude`
	missing := `"` + filepath.Join(dir, "gone", "tokensaver") + `"`
	for _, commands := range [][]string{
		{missing + " hook claude --extra"},
		{missing + " hook codex"},
		{missing + " hook"},
		{"gone/tokensaver hook claude"},
		{missing + " hook claude", "tokensaver hook claude"},
		{missing + " hook claude", `"` + current + `" hook claude --extra`},
	} {
		var children []any
		for _, c := range commands {
			children = append(children, map[string]any{"type": "command", "command": c})
		}
		settings := map[string]any{"hooks": map[string]any{"PreToolUse": []any{
			map[string]any{"matcher": "Bash", "hooks": children},
		}}}
		if Install(settings, command) {
			t.Errorf("%q: install changed the document", commands)
		}
		for i, c := range commands {
			if got := children[i].(map[string]any)["command"]; got != c {
				t.Errorf("%q: hook %d became %v", commands, i, got)
			}
		}
	}
}
