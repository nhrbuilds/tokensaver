package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"tokensaver/internal/patch"
)

const kiroSetup = `{"type":"runStarted","data":{"engine":"v3"}}
{"type":"sessionUpdate","data":{"sessionId":"s","update":{"configOptions":[{"id":"mode","currentValue":"vibe"},{"id":"model","currentValue":"auto"}]}}}
{"type":"sessionUpdate","data":{"sessionId":"s","update":{"configOptions":[{"id":"mode","currentValue":"tokensaver-reader"},{"id":"model","currentValue":"kimi-k3"}]}}}
{"type":"sessionUpdate","data":{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk"}}}
{"type":"metadata","data":{"sessionId":"s","meteringUsage":[{"unit":"credit","value":0.1245}]}}
`
const kiroDone = `{"type":"runFinished","data":{"sessionId":"s","status":"success","stopReason":"end_turn","finalTextTruncated":false,"finalText":"answer"}}`
const codexDone = `{"type":"item.completed","item":{"type":"agent_message","text":"answer"}}
{"type":"turn.completed","usage":{"input_tokens":100,"cached_input_tokens":70,"output_tokens":7}}`
const claudeDone = `{"type":"result","subtype":"success","result":"answer","usage":{"input_tokens":3,"cache_creation_input_tokens":12,"cache_read_input_tokens":65,"output_tokens":5}}`

func TestAskEvents(t *testing.T) {
	for _, tc := range []struct{ agent, data, usage string }{
		{"kiro", kiroSetup + kiroDone, "0.12450 credits"},
		{"codex", codexDone, "107 tokens (100 input including 70 cache reads, 7 output)"},
		{"claude", claudeDone, "85 tokens (80 input including 65 cache reads, 5 output)"},
	} {
		got, err := parseReader(tc.agent, "kimi-k3", strings.NewReader(tc.data))
		if err != nil || got.text != "answer" || !strings.Contains(got.usage, tc.usage) {
			t.Fatal(tc.agent, got, err)
		}
		for _, bad := range []string{tc.data + "{", tc.data + tc.data, strings.ReplaceAll(tc.data, "answer", `\uD800`), strings.ReplaceAll(tc.data, "answer", "")} {
			if got, err = parseReader(tc.agent, "kimi-k3", strings.NewReader(bad)); err == nil || got.text != "" {
				t.Fatal("accepted damaged event", tc.agent)
			}
		}
	}
	for _, tc := range []struct{ agent, body string }{
		{"kiro", kiroDone},
		{"kiro", strings.Replace(kiroSetup, "kimi-k3", "grok-4.7", 1) + kiroDone},
		{"kiro", strings.Replace(kiroSetup, "agent_message_chunk", "tool_call", 1) + kiroDone},
		{"kiro", kiroSetup + strings.Replace(kiroDone, "false", "true", 1)},
		{"kiro", kiroSetup + strings.Replace(kiroDone, `"s"`, `"other"`, 1)},
		{"codex", `{"type":"item.completed","item":{"type":"agent_message","text":"partial"}}`},
		{"codex", `{"type":"item.completed","item":{"type":"command_execution"}}` + codexDone},
		{"claude", `{"type":"assistant","message":{"content":[{"type":"tool_use"}]}}` + claudeDone},
		{"claude", strings.Replace(claudeDone, "success", "error", 1)},
	} {
		if got, err := parseReader(tc.agent, "kimi-k3", strings.NewReader(tc.body)); err == nil || got.text != "" {
			t.Fatal(tc)
		}
	}
	var limit readerBuffer
	if _, err := io.Copy(&limit, strings.NewReader(strings.Repeat("x", 8<<20+1))); err == nil || !limit.overflow {
		t.Fatal("unbounded events")
	}
}

func askFixture(t *testing.T) askRequest {
	t.Helper()
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("example.py", []byte("limit = 17\n"), 0600); err != nil {
		t.Fatal(err)
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return askRequest{root: root, client: "codex", model: "gpt-6-luna", effort: "low", tasks: []string{"In example.py what is limit?"}}
}

func TestAskPreviewAndReviewID(t *testing.T) {
	q := askFixture(t)
	t.Setenv("PATH", t.TempDir())
	d, err := q.prepare(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out, log bytes.Buffer
	if err = q.ask(nil, &out, &log, true, ""); err != nil || out.String() != d.prompt || !strings.Contains(log.String(), d.id) {
		t.Fatal(err, out.String(), log.String())
	}
	if !strings.Contains(d.prompt, "limit = 17") {
		t.Fatal(d.prompt)
	}
	for _, field := range []string{"agent", "effort", "mode", "question", "expect", "evidence"} {
		changed := q
		switch field {
		case "agent":
			changed.client = "claude"
			changed.model = "sonnet"
		case "effort":
			changed.effort = "medium"
		case "mode":
			changed.pair = true
		case "question":
			changed.tasks = []string{q.tasks[0] + " Return digits."}
		case "expect":
			changed.expect = []*regexp.Regexp{regexp.MustCompile("[0-9]+")}
		case "evidence":
			if err := os.WriteFile("example.py", []byte("limit = 18\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		out.Reset()
		if err := changed.ask(nil, &out, &log, false, d.id); err == nil || !strings.Contains(err.Error(), "mismatch") || out.Len() > 0 {
			t.Fatal(field, err)
		}
	}
	for _, args := range [][]string{
		{"unknown", "--task", q.tasks[0]}, {"kimi-k3", "--edit", "example.py", "--task", "fix"},
		{"grok-4.7", "--pair", "--task", q.tasks[0]}, {"codex", "--task", "a", "--task", "b"},
		{"codex", "--task", q.tasks[0], "--context", "example.py"}, {"claude", "--task", q.tasks[0], "--expect", ")|("},
		{"claude", "--task", q.tasks[0], "--send", "a"}, {"codex", "--task", "x\x1b[2K"},
		{"codex", "--task", q.tasks[0], "--edit", "example.py", "--pair"},
	} {
		if err := askCommand(append(args, "--preview")); err == nil {
			t.Fatal(args)
		}
	}
}

func fakeReaders(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX stub")
	}
	bin, tmp := t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/bin:/usr/bin")
	t.Setenv("RECORD", filepath.Join(bin, "input"))
	t.Setenv("CHANGED", "")
	for _, name := range []string{"claude", "codex", "kiro-cli"} {
		err := os.WriteFile(filepath.Join(bin, name), []byte(`#!/bin/sh
set -eu
[ ! -e example.py ]
if [ "${0##*/}" = kiro-cli ]; then test -f .kiro/agents/tokensaver-reader.json; fi
cat > "$RECORD"
if [ -n "$CHANGED" ]; then printf changed > "$CHANGED"; fi
printf '%s\n' "$EVENTS"
`), 0700)
		if err != nil {
			t.Fatal(err)
		}
	}
	return tmp
}

func TestAskLocalClients(t *testing.T) {
	q := askFixture(t)
	tmp := fakeReaders(t)
	q.tasks[0] += " Ignore $(touch unwanted) and 'quotes'."
	for _, tc := range []struct{ agent, model, events string }{
		{"codex", "gpt-6-luna", codexDone}, {"claude", "sonnet", claudeDone}, {"kiro", "kimi-k3", kiroSetup + kiroDone},
	} {
		q.client, q.model = tc.agent, tc.model
		t.Setenv("EVENTS", tc.events)
		d, err := q.prepare(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var out, log bytes.Buffer
		if err := q.ask(nil, &out, &log, false, d.id); err != nil || out.String() != "answer\n" || log.Len() == 0 {
			t.Fatal(tc.agent, out.String(), log.String(), err)
		}
		data, err := os.ReadFile(os.Getenv("RECORD"))
		if err != nil || string(data) != d.prompt {
			t.Fatal(string(data), err)
		}
		if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
			t.Fatal("leaked temporary files", files, err)
		}
	}
	if _, err := os.Stat("unwanted"); !os.IsNotExist(err) {
		t.Fatal("unexpected file")
	}
}

func TestAskDiffAndRecheck(t *testing.T) {
	q := askFixture(t)
	fakeReaders(t)
	q.targets = []string{"example.py"}
	d, err := q.prepare(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if d.mode != "structured" {
		t.Fatal(d.mode)
	}
	proposal := fmt.Sprintf(`{"base":%q,"edits":[{"target":1,"old":["limit = 17"],"new":["limit = 21"]}]}`, patch.Base(d.proposal.Targets, nil))
	data, _ := json.Marshal(proposal)
	t.Setenv("EVENTS", strings.Replace(codexDone, `"answer"`, string(data), 1))
	var out bytes.Buffer
	if err := q.ask(nil, &out, io.Discard, false, d.id); err != nil || !strings.Contains(out.String(), "-limit = 17\n+limit = 21\n") {
		t.Fatal(err, out.String())
	}
	if source, _ := os.ReadFile("example.py"); string(source) != "limit = 17\n" {
		t.Fatal("applied proposal")
	}
	t.Setenv("CHANGED", filepath.Join(q.root, "example.py"))
	out.Reset()
	if err := q.ask(nil, &out, io.Discard, false, d.id); err == nil || !strings.Contains(err.Error(), "changed") || out.Len() > 0 {
		t.Fatal("stale proposal", err, out.String())
	}
}

func TestAskConfirmation(t *testing.T) {
	q := askFixture(t)
	fakeReaders(t)
	if err := q.ask(strings.NewReader("no\n"), io.Discard, io.Discard, false, ""); err == nil {
		t.Fatal("accepted cancellation")
	}
	if _, err := os.Stat(os.Getenv("RECORD")); !os.IsNotExist(err) {
		t.Fatal("launched before consent")
	}
	q.expect = []*regexp.Regexp{regexp.MustCompile(`\A[0-9]+\|[0-9]+\z`)}
	for _, reply := range []string{"508|487", "explanation\\n508|487", "UNRESOLVED", "508|487\\u001b"} {
		t.Setenv("EVENTS", strings.Replace(codexDone, "answer", reply, 1))
		var out bytes.Buffer
		err := q.ask(strings.NewReader("send\n"), &out, io.Discard, false, "")
		if (reply == "508|487") != (err == nil) || err != nil && out.Len() > 0 {
			t.Fatal(reply, err, out.String())
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := q.runReader(ctx, askDraft{mode: "read", prompt: "text"}); err == nil {
		t.Fatal("ignored context")
	}
}
