package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// tempHome points HOME at a fresh directory so the settings commands never
// touch the real home.
func tempHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return home
}

func TestInitClaudeUserScope(t *testing.T) {
	home := tempHome(t)
	if err := initCommand([]string{"--agent", "claude", "--yes"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".claude", "settings.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	hooks1 := settings["hooks"].(map[string]any)
	pre := hooks1["PreToolUse"].([]any)
	if len(pre) != 1 {
		t.Fatalf("expected one PreToolUse entry, got %d", len(pre))
	}
	entry := pre[0].(map[string]any)
	if entry["matcher"] != "Bash" {
		t.Fatalf("matcher = %v", entry["matcher"])
	}
	group := entry["hooks"].([]any)
	command := group[0].(map[string]any)
	if command["type"] != "command" {
		t.Fatalf("type = %v", command["type"])
	}
	if !strings.HasSuffix(command["command"].(string), "hook claude") {
		t.Fatalf("command = %v", command["command"])
	}
}

// TestInitIdempotent pre-writes a settings file with a genuine tokensaver
// entry: os.Executable in tests is the test binary, which IsOurs correctly
// does not treat as tokensaver.
func TestInitIdempotent(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	existing := `{"model":"sonnet","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/tokensaver hook claude"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "claude", "--yes"}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != existing {
		t.Fatalf("init on installed settings changed the file:\n%s", after)
	}
}

func TestInitPreservesForeignEntriesAndBacksUp(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	existing := `{"model":"sonnet","hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/bin/some-linter"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "claude", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	if settings["model"] != "sonnet" {
		t.Fatalf("model key lost: %v", settings)
	}
	pre := settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pre) != 2 {
		t.Fatalf("foreign entry lost: %v", pre)
	}
	backup, err := os.ReadFile(path + ".bak")
	if err != nil {
		t.Fatalf("no backup written: %v", err)
	}
	if string(backup) != existing {
		t.Fatalf("backup is not the original file: %s", backup)
	}
}

func TestInitUninstallKeepsForeignEntries(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	before := `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/local/bin/tokensaver hook claude"}]},{"matcher":"Bash","hooks":[{"type":"command","command":"/usr/bin/some-linter"}]}]}}`
	if err := os.WriteFile(path, []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "claude", "--yes", "--uninstall"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		t.Fatal("bad settings after uninstall")
	}
	hooks1, ok := settings["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("foreign entry lost entirely: %v", settings)
	}
	pre, ok := hooks1["PreToolUse"].([]any)
	if !ok || len(pre) != 1 {
		t.Fatalf("foreign PreToolUse entry lost: %v", hooks1)
	}
	entry := pre[0].(map[string]any)
	group := entry["hooks"].([]any)
	if group[0].(map[string]any)["command"] != "/usr/bin/some-linter" {
		t.Fatalf("wrong entry kept: %v", entry)
	}
}

func TestInitProjectScope(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	t.Chdir(dir)
	if err := initCommand([]string{"--agent", "claude", "--scope", "project", "--yes"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, ".claude", "settings.json")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("project settings not written: %v", err)
	}
}

func TestInitCodexHome(t *testing.T) {
	home := tempHome(t)
	codex := filepath.Join(home, "codex-home")
	t.Setenv("CODEX_HOME", codex)
	if err := initCommand([]string{"--agent", "codex", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(codex, "hooks.json")); err != nil {
		t.Fatalf("codex hooks.json not written: %v", err)
	}
	if err := initCommand([]string{"--agent", "codex", "--scope", "project", "--yes"}); err == nil {
		t.Fatal("codex project scope must be rejected")
	}
}

func TestInitCodexWithoutCodexHome(t *testing.T) {
	home := tempHome(t)
	t.Setenv("CODEX_HOME", "")
	if err := initCommand([]string{"--agent", "codex", "--yes"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".codex", "hooks.json")); err != nil {
		t.Fatalf("default codex hooks.json not written: %v", err)
	}
}

func TestInitMalformedSettingsFails(t *testing.T) {
	home := tempHome(t)
	path := filepath.Join(home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := initCommand([]string{"--agent", "claude", "--yes"}); err == nil {
		t.Fatal("malformed settings must fail")
	}
}

func TestInitDryRunWritesNothing(t *testing.T) {
	home := tempHome(t)
	if err := initCommand([]string{"--agent", "claude", "--yes", "--dry-run"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote a file")
	}
}

func TestInitBadAgent(t *testing.T) {
	if err := initCommand([]string{"--agent", "windsurf", "--yes"}); err == nil {
		t.Fatal("unknown agent must fail")
	}
}

func TestInitUsesAbsolutePath(t *testing.T) {
	home := tempHome(t)
	if err := initCommand([]string{"--agent", "claude", "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		t.Fatal(err)
	}
	pre := settings["hooks"].(map[string]any)["PreToolUse"].([]any)
	entry := pre[0].(map[string]any)
	group := entry["hooks"].([]any)
	command := group[0].(map[string]any)["command"].(string)
	// init quotes the executable so paths with spaces survive; the hook
	// detection must tolerate exactly this form.
	exe := strings.Fields(command)[0]
	exe = strings.Trim(exe, `"'`)
	if !filepath.IsAbs(exe) {
		t.Fatalf("hook command is not absolute: %q", command)
	}
	if !strings.HasPrefix(command, `"`) {
		t.Fatalf("hook command does not quote the executable: %q", command)
	}
}

func TestInitPromptCancelledWithoutYes(t *testing.T) {
	// stdin is a pipe under go test, so no prompt is shown and the change is
	// applied only with --yes; without it the command must still apply when
	// stdin is not a terminal. The prompt path itself needs a terminal and is
	// not testable here.
	home := tempHome(t)
	if err := initCommand([]string{"--agent", "claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "settings.json")); err != nil {
		t.Fatalf("non-terminal stdin must apply without --yes: %v", err)
	}
}

// runBinaryStdin runs the real binary with input on stdin and a temp home.
func runBinaryStdin(t *testing.T, input string, extra map[string]string, argv ...string) (string, int) {
	t.Helper()
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	home := os.Getenv("HOME")
	cmd := exec.Command(bin, argv...)
	cmd.Stdin = strings.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	env := os.Environ()[:0:0]
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if _, overridden := extra[key]; overridden || key == "HOME" || key == "USERPROFILE" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+home, "USERPROFILE="+home, "TOKENSAVER_ANALYTICS=off")
	for k, v := range extra {
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	code := 0
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if !errors.As(err, &ee) {
			t.Fatal(err)
		}
		code = ee.ExitCode()
	}
	return out.String(), code
}

func TestHookCommandRealBinary(t *testing.T) {
	bin, err := buildBinary()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	needSh(t)
	home := tempHome(t)
	dir := t.TempDir()
	t.Chdir(dir)
	payload := `{"tool_name":"Bash","tool_input":{"command":"git status"}}`

	out, code := runBinaryStdin(t, payload, map[string]string{"HOME": home}, "hook", "claude")
	if code != 0 {
		t.Fatalf("exit %d, out %q", code, out)
	}
	var body map[string]any
	if json.Unmarshal([]byte(out), &body) != nil {
		t.Fatalf("output is not JSON: %q", out)
	}
	if strings.Contains(out, "permissionDecision") {
		t.Fatal("claude output contains permissionDecision")
	}
	inner := body["hookSpecificOutput"].(map[string]any)
	updated := inner["updatedInput"].(map[string]any)
	if updated["command"] != "tokensaver run --hook-agent=claude -- git status" {
		t.Fatalf("rewritten command = %v", updated["command"])
	}

	// Off: nothing printed, exit 0.
	out, code = runBinaryStdin(t, payload, map[string]string{
		"HOME": home, "TOKENSAVER_HOOK": "off",
	}, "hook", "claude")
	if code != 0 || out != "" {
		t.Fatalf("off: exit %d, out %q", code, out)
	}

	// Malformed input: nothing printed, exit 0.
	out, code = runBinaryStdin(t, "{broken", nil, "hook", "claude")
	if code != 0 || out != "" {
		t.Fatalf("malformed: exit %d, out %q", code, out)
	}

	// No rewrite needed: nothing printed, exit 0.
	out, code = runBinaryStdin(t, `{"tool_name":"Bash","tool_input":{"command":"sudo git status"}}`, map[string]string{"HOME": home}, "hook", "claude")
	if code != 0 || out != "" {
		t.Fatalf("no rewrite: exit %d, out %q", code, out)
	}

	// Codex gets the allow decision.
	out, _ = runBinaryStdin(t, payload, map[string]string{"HOME": home}, "hook", "codex")
	if !strings.Contains(out, `"permissionDecision":"allow"`) {
		t.Fatalf("codex output missing allow: %q", out)
	}

	// Excluded command: silent.
	out, code = runBinaryStdin(t, payload, map[string]string{
		"HOME": home, "TOKENSAVER_HOOK_EXCLUDE": "^git",
	}, "hook", "claude")
	if code != 0 || out != "" {
		t.Fatalf("excluded: exit %d, out %q", code, out)
	}

	// Vibe gets the snake_case envelope with no decision field, driven by
	// the same payload shape Vibe's pre_tool hook sends.
	vibePayload := `{"hook_event_name":"pre_tool","tool_name":"file_system.bash","tool_input":{"command":"git status"}}`
	out, code = runBinaryStdin(t, vibePayload, map[string]string{"HOME": home}, "hook", "vibe")
	if code != 0 {
		t.Fatalf("vibe exit %d, out %q", code, out)
	}
	if out != `{"hook_specific_output":{"tool_input":{"command":"tokensaver run --hook-agent=vibe -- git status"}}}`+"\n" {
		t.Fatalf("vibe output = %q", out)
	}

	// Vibe payloads without a command (read_file, edit) stay silent.
	out, code = runBinaryStdin(t, `{"tool_name":"file_system.read_file","tool_input":{"path":"a.go"}}`, map[string]string{"HOME": home}, "hook", "vibe")
	if code != 0 || out != "" {
		t.Fatalf("vibe no-command: exit %d, out %q", code, out)
	}
}

func TestRewriteCommandExitCodes(t *testing.T) {
	tempHome(t)
	dir := t.TempDir()
	t.Chdir(dir)
	captureStdout(t, func() {
		if err := rewriteCommand([]string{"--", "git status"}); err != nil {
			t.Fatalf("rewrite git status: %v", err)
		}
		err := rewriteCommand([]string{"--", "curl http://example.com"})
		var ee *ExitError
		if err == nil {
			t.Fatal("unwrappable command must exit 1")
		} else if !errors.As(err, &ee) || ee.Code != 1 {
			t.Fatalf("want ExitError{1}, got %v", err)
		}
		if err := rewriteCommand([]string{}); err == nil {
			t.Fatal("empty command must fail")
		}
	})
}

// captureStdout redirects os.Stdout to a pipe while fn runs and discards the
// output; the assertions here are on returned errors, not printed bytes.
func captureStdout(t *testing.T, fn func()) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	defer func() {
		os.Stdout = old
		r.Close()
	}()
	go func() { io.Copy(io.Discard, r); r.Close() }()
	fn()
	w.Close()
}
