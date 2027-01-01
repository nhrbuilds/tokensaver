package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAskGroupFlags(t *testing.T) {
	q := askFixture(t)
	t.Setenv("PATH", t.TempDir())
	args := []string{"claude", "--preview", "--answers-json", "--task", q.tasks[0], "--task", "What is the first line of example.py?"}
	for _, client := range []string{"claude", "kimi-k3", "grok-4.7", "codex"} {
		args[0] = client
		var err error
		contract := "array of exactly 2 items"
		if client == "codex" {
			args[2] = "--review-json"
			contract = "each question 1 through 2"
		}
		out := captureOutput(t, func() { err = askCommand(args) })
		if err != nil || !strings.Contains(out, "For 1, 2") || strings.Count(out, "limit = 17") != 1 || !strings.Contains(out, contract) {
			t.Fatal(client, out, err)
		}
	}
	for _, flags := range [][]string{
		{"codex", "--task", q.tasks[0], "--answers-json"},
		{"claude", "--task", q.tasks[0], "--review-json"},
		{"codex", "--task", q.tasks[0], "--answers-json", "--review-json"},
		{"codex", "--task", q.tasks[0], "--review-json", "--pair"},
		{"codex", "--task", q.tasks[0], "--review-json", "--edit", "example.py"},
		{"claude", "--task", q.tasks[0], "--edit", "example.py", "--answers-json"},
		{"claude", "--task", q.tasks[0], "--pair", "--answers-json"},
		{"claude", "--task", q.tasks[0], "--create", "f", "--answers-json"},
		{"claude", "--task", q.tasks[0], "--answers-json", "--tasks-stdin"},
		{"claude", "--tasks-stdin"},
		{"claude", "--task", q.tasks[0], "--task", q.tasks[0]},
		{"claude", "--task", q.tasks[0], "--expect", "x", "--expect", "y"},
		append(append([]string{}, args...), "--expect", "x"),
		append(append([]string{}, args...), "--task", "missing-file.txt"),
		append(append([]string{}, args...), "--task", "example.py password=synthetic-private-value"),
		append(append([]string{}, args...), "--task", "example.py\u202e"),
	} {
		if err := askCommand(append(flags, "--preview")); err == nil {
			t.Fatal("accepted", flags)
		}
	}
}

func TestAskGroupResponse(t *testing.T) {
	q := askFixture(t)
	fakeReaders(t)
	q.answersJSON = true
	q.tasks = append(q.tasks, "Which variable is in example.py?")
	q.expect = []*regexp.Regexp{regexp.MustCompile(`\A[0-9]+\z`), regexp.MustCompile(`\A[a-z]+\z`)}
	for _, client := range []struct{ name, model, events string }{
		{"claude", "sonnet", claudeDone},
		{"kiro", "kimi-k3", kiroSetup + kiroDone},
		{"kiro", "grok-4.7", strings.ReplaceAll(kiroSetup+kiroDone, "kimi-k3", "grok-4.7")},
	} {
		q.client, q.model = client.name, client.model
		d, err := q.prepare(t.Context())
		if err != nil || d.mode != "questions" {
			t.Fatal(d.mode, err)
		}
		for _, text := range []string{`[ "17", "limit" ]`, `["17","wrong format"]`, `["17","UNRESOLVED"]`, `["17",null]`, `["17"]`, `["limit","17"]`, `["17","limit"] trailing`} {
			raw, _ := json.Marshal(text)
			t.Setenv("EVENTS", strings.Replace(client.events, `"answer"`, string(raw), 1))
			var out bytes.Buffer
			err := q.ask(nil, &out, io.Discard, false, d.id)
			if text == `[ "17", "limit" ]` {
				if err != nil || out.String() != "[\"17\",\"limit\"]\n" {
					t.Fatal(client.model, out.String(), err)
				}
			} else if err == nil || out.Len() != 0 {
				t.Fatal(client.model, text, out.String(), err)
			}
		}
	}
	q.expect = nil
	for _, text := range []string{`["17","\u001b[2J"]`, `["17","l\u202eimit"]`, `["17","\u0070assword=synthetic-private-value"]`, `["17","\udc00"]`} {
		if out, err := q.checkedAnswers(text); err == nil || out != "" {
			t.Fatal("unsafe reply", err)
		}
	}
}

func TestAskGroupedReviewBinding(t *testing.T) {
	q := askFixture(t)
	fakeReaders(t)
	q.client, q.model, q.answersJSON = "claude", "sonnet", true
	q.tasks = append(q.tasks, "Name the variable in example.py.")
	d, err := q.prepare(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		other := q
		if i == 0 {
			other.tasks = []string{q.tasks[1], q.tasks[0]}
		} else {
			other.expect = []*regexp.Regexp{regexp.MustCompile("x"), regexp.MustCompile("y")}
		}
		if err := other.ask(nil, io.Discard, io.Discard, false, d.id); err == nil || !strings.Contains(err.Error(), "mismatch") {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(os.Getenv("RECORD")); !os.IsNotExist(err) {
		t.Fatal("started a client")
	}
	t.Setenv("CHANGED", filepath.Join(q.root, "example.py"))
	t.Setenv("EVENTS", strings.Replace(claudeDone, `"answer"`, `"[\"17\",\"limit\"]"`, 1))
	var out bytes.Buffer
	if err := q.ask(nil, &out, io.Discard, false, d.id); err == nil || !strings.Contains(err.Error(), "changed") || out.Len() != 0 {
		t.Fatal(out.String(), err)
	}
}

func TestIndexedAnswerOrder(t *testing.T) {
	q := askFixture(t)
	q.answersJSON = true
	q.tasks = append(q.tasks, "Name the variable in example.py")
	q.expect = []*regexp.Regexp{regexp.MustCompile(`^17$`), regexp.MustCompile(`^limit$`)}
	evidence := [][]string{{"File a\n> size = 17"}, {"File b\n> limit = 40"}}
	check := func(raw string) (string, error) {
		return q.checkedReview([]byte(raw), evidence)
	}
	const good = `{"q2":"limit","e1":["size = 17"],"q1":"17","e2":["limit = 40"]}`
	if got, err := check(good); err != nil || got != `[{"answer":"17","quotes":["size = 17"]},{"answer":"limit","quotes":["limit = 40"]}]` {
		t.Fatal(got, err)
	}
	for _, bad := range []string{
		"null", `["17","limit"]`, good + "{}", strings.Replace(good, `"e1":["size = 17"],`, "", 1),
		strings.Replace(good, "size = 17", "limit = 40", 1),
		strings.Replace(good, "size = 17", "size\\n=", 1),
		strings.Replace(good, "size = 17", " ", 1),
		strings.Replace(good, "size = 17", "File a", 1),
		strings.Replace(good, `["size = 17"]`, `[]`, 1),
		strings.Replace(good, `["size = 17"]`, `["17","limit"]`, 1),
		strings.Replace(good, `["size = 17"]`, `["17","17","17","17","17","17","17","17","17"]`, 1),
		strings.Replace(good, `"q1"`, `"q1":"17","q1"`, 1),
		strings.Replace(good, `"e2"`, `"\u00652":"limit","e2"`, 1),
		strings.Replace(good, `"e1"`, `"e1":null,"e1"`, 1),
		strings.Replace(good, `"q1"`, `"Q1"`, 1),
		strings.Replace(good, `"q1"`, `"q3"`, 1),
		strings.Replace(good, `"q1"`, `"q01"`, 1),
		strings.Replace(good, `"q1"`, `"q0"`, 1),
	} {
		if out, err := check(bad); err == nil || out != "" {
			t.Fatal("accepted malformed response", bad)
		}
	}
	for _, bad := range []string{"null", "17", `"UNRESOLVED"`, `"wrong"`, `"l\ud890imit"`, `""`} {
		if out, err := check(strings.Replace(good, `"17"`, bad, 1)); err == nil || out != "" {
			t.Fatal("accepted invalid answer", bad)
		}
	}
	q.expect = nil
	for _, bad := range []string{`"\u001b"`, `"a\u202eb"`, `"\u0070assword=not-public-example"`} {
		if out, err := check(strings.Replace(good, `"17"`, bad, 1)); err == nil || out != "" {
			t.Fatal("unsafe output")
		}
	}
}

func TestIndexedCodexReview(t *testing.T) {
	q := askFixture(t)
	tmp := fakeReaders(t)
	q.answersJSON = true
	q.tasks = append(q.tasks, "Name the variable in example.py")
	d, err := q.prepare(t.Context())
	if err != nil || !strings.HasPrefix(d.prompt, "TokenSaver questions 2\n") || d.mode != "indexed" {
		t.Fatal(d, err)
	}
	bin := filepath.Dir(os.Getenv("RECORD"))
	if err = os.WriteFile(filepath.Join(bin, "codex"), []byte(`#!/bin/sh
set -eu
found=0
while [ "$#" -gt 0 ]; do
  if [ "$1" = "--output-schema" ]; then cp "$2" "$RECORD.schema"; found=1; fi
  shift
done
test "$found" = 1
cat > "$RECORD"
printf '%s\n' "$EVENTS"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("EVENTS", strings.Replace(codexDone, `"answer"`, `"{\"q2\":\"limit\",\"e1\":[\"17\"],\"e2\":[\"limit\"],\"q1\":\"17\"}"`, 1))
	var out bytes.Buffer
	if err = q.ask(nil, &out, io.Discard, false, d.id); err != nil || out.String() != `[{"answer":"17","quotes":["17"]},{"answer":"limit","quotes":["limit"]}]`+"\n" {
		t.Fatal(err, out.String())
	}
	var schema struct {
		Required   []string
		Properties map[string]struct {
			Type     any
			MaxItems int
			Items    struct{ Type string }
		}
		AdditionalProperties *bool
	}
	raw, err := os.ReadFile(os.Getenv("RECORD") + ".schema")
	if err != nil || json.Unmarshal(raw, &schema) != nil || len(schema.Properties) != 4 || strings.Join(schema.Required, ",") != "e1,q1,e2,q2" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatal(string(raw), err)
	}
	for _, k := range schema.Required {
		prop := schema.Properties[k]
		if k[0] == 'e' {
			if prop.Type != "array" || prop.MaxItems != 8 || prop.Items.Type != "string" {
				t.Fatal(k)
			}
			continue
		}
		if raw, _ := json.Marshal(prop.Type); string(raw) != `["string","null"]` {
			t.Fatal(k)
		}
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}

func TestReviewScopes(t *testing.T) {
	q := askFixture(t)
	q.answersJSON = true
	if err := os.WriteFile(filepath.Join(q.root, "other.py"), []byte("threshold = 59\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{1, 8} {
		for len(q.tasks) < count {
			q.tasks = append(q.tasks, "Which threshold does other.py set?")
		}
		draft, err := q.prepare(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		response := map[string]any{"q1": "17", "e1": []string{"limit", "17"}}
		for i := 2; i <= count; i++ {
			response[fmt.Sprintf("q%d", i)] = "59"
			response[fmt.Sprintf("e%d", i)] = []string{"threshold = 59"}
		}
		raw, _ := json.Marshal(response)
		if _, err := q.checkedReview(raw, draft.evidence); err != nil {
			t.Fatal(err)
		}
		response["e1"] = []string{"threshold = 59"}
		raw, _ = json.Marshal(response)
		if out, err := q.checkedReview(raw, draft.evidence); err == nil || out != "" {
			t.Fatal("accepted another file as evidence")
		}
	}
}
