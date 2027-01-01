package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const ocBegin = `{"type":"step_start","sessionID":"s","part":{"type":"step-start","sessionID":"s","messageID":"m"}}`
const ocText = `{"type":"text","sessionID":"s","part":{"type":"text","text":"answer","sessionID":"s","messageID":"m"}}`
const ocFinish = `{"type":"step_finish","sessionID":"s","part":{"type":"step-finish","reason":"stop","sessionID":"s","messageID":"m","cost":0,"tokens":{"input":101,"cache":{"read":25,"write":30},"output":10,"reasoning":4}}}`

func TestOpenCodeEvents(t *testing.T) {
	ok := ocBegin + ocText + ocFinish
	result, err := parseOpenCode(strings.NewReader(ok))
	if err != nil || result.text != "answer" || result.usage != "opencode reported 170 tokens (156 input including 25 cache reads, 10 output, 4 reasoning)" {
		t.Fatal(result, err)
	}
	for _, bad := range []string{
		"", ocBegin + ocText, ocText + ocFinish, ok + ocFinish, ocBegin + ocText + ocText + ocFinish,
		ocBegin + strings.Replace(ocText, `"text"`, `"tool_use"`, 1) + ocFinish,
		ocBegin + strings.Replace(ocText, `"m"`, `"other"`, 1) + ocFinish,
		ocBegin + strings.ReplaceAll(ocText, `"s"`, `"other"`) + ocFinish,
		strings.Replace(ok, `"reason":"stop"`, `"reason":"length"`, 1),
		strings.Replace(ok, `"cost":0`, `"cost":0.003`, 1),
		strings.Replace(ok, `"write":30`, `"write":-1`, 1),
		strings.Replace(ok, `"reasoning":4`, `"reasoning":null`, 1),
		strings.Replace(ok, "answer", "\\udc00", 1),
	} {
		result, err := parseOpenCode(strings.NewReader(bad))
		if err == nil || result != (readerResult{}) {
			t.Fatalf("accepted %q", bad)
		}
	}
	result, err = parseOpenCode(strings.NewReader(ocBegin + `{"type":"error","error":{"type":"provider.free-limit"}}`))
	if err == nil || !strings.Contains(err.Error(), "free model limit") || result.text != "" {
		t.Fatal(result, err)
	}
}

func TestOpenCodeReaderOptions(t *testing.T) {
	if err := configCommand([]string{"opencode", "--reader", "--stdio"}); err == nil {
		t.Fatal("mixed reader and MCP profiles")
	}
	var cfg struct {
		Agents map[string]struct {
			Mode, System string
			Permissions  []struct{ Action, Resource, Effect string }
		}
	}
	profile := captureOutput(t, func() {
		if err := configCommand([]string{"opencode", "--reader"}); err != nil {
			t.Fatal(err)
		}
	})
	if err := json.Unmarshal([]byte(profile), &cfg); err != nil {
		t.Fatal(err)
	}
	a := cfg.Agents["tokensaver-reader"]
	if len(cfg.Agents) != 1 || a.Mode != "primary" || a.System == "" || len(a.Permissions) != 1 || a.Permissions[0].Action != "*" || a.Permissions[0].Resource != "*" || a.Permissions[0].Effect != "deny" {
		t.Fatal(profile)
	}
	q := askFixture(t)
	for _, args := range [][]string{{"opencode", "--effort", "low"}, {"opencode", "--model", "other/free"}, {"opencode", "--model", ""}, {"opencode", "--pair"}, {"opencode", "--edit", "example.py"}, {"claude", "--model", openCodeMiMo}} {
		if err := askCommand(append(args, "--root", q.root, "--preview", "--task", q.tasks[0])); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	q.client, q.model, q.effort = "opencode", openCodeDeepSeek, ""
	first, err := q.prepare(t.Context())
	if err != nil || strings.Contains(first.prompt, "Read more") {
		t.Fatal(err, first.prompt)
	}
	q.model = openCodeMiMo
	other, err := q.prepare(t.Context())
	if err != nil || first.id == other.id || first.prompt != other.prompt {
		t.Fatal("review ID failed to bind model", err)
	}
	q.answersJSON = true
	q.tasks = append(q.tasks, "What is limit in example.py?")
	group, err := q.prepare(t.Context())
	if err != nil || !strings.Contains(group.prompt, "array of exactly 2") {
		t.Fatal(err, group.prompt)
	}
}

func TestOpenCodeStandalone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stub")
	}
	dir, bin := t.TempDir(), t.TempDir()
	q := askFixture(t)
	q.client, q.model, q.effort = "opencode", openCodeMiMo, ""
	t.Setenv("TMPDIR", canonicalDir(t, dir))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	for _, key := range []string{"OPENCODE_CONFIG", "OPENCODE_API_KEY", "OPENCODE_CONFIG_CONTENT", "OPENAI_API_KEY"} {
		t.Setenv(key, "test-only")
	}
	script := `#!/bin/sh
set -eu
test "$*" = "run --standalone --archived --format json --title TokenSaver question --agent tokensaver-reader -m opencode/mimo-v2.6-flash-free"
test -z "${OPENCODE_CONFIG-}${OPENCODE_API_KEY-}${OPENAI_API_KEY-}${OPENCODE_CONFIG_CONTENT-}"
test "$HOME" = "$PWD"
test "$TMPDIR" = "$PWD"
test -f opencode.json
test ! -e example.py
cat > "${0%/*}/draft"
printf '%s\n' '` + ocBegin + ocText + ocFinish + `'
`
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	draft, err := q.prepare(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out, log bytes.Buffer
	if err = q.ask(nil, &out, &log, false, draft.id); err != nil || out.String() != "answer\n" {
		t.Fatal(out.String(), err)
	}
	raw, err := os.ReadFile(filepath.Join(bin, "draft"))
	if err != nil || string(raw) != draft.prompt {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
