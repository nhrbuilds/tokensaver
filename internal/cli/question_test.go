package cli

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestQuestionInput(t *testing.T) {
	valid := strings.Repeat("x", 8192)
	for _, in := range []string{"one\ntwo", "one\r\ntwo\r\n", strings.Repeat(valid+"\r\n", 8)} {
		got, err := readQuestions(strings.NewReader(in))
		if err != nil || strings.Join(got, "\n") != strings.TrimSuffix(strings.ReplaceAll(in, "\r\n", "\n"), "\n") {
			t.Fatal(len(got), err)
		}
	}
	for _, in := range []string{"", "\xff", "x\x00", "\n", "one\n\n", "one\rnext", "   \nother", valid + "x", strings.Repeat("x\n", 9), strings.Repeat(valid, 9)} {
		if got, err := readQuestions(strings.NewReader(in)); err == nil || got != nil {
			t.Fatalf("accepted invalid input of length %d", len(in))
		}
	}
}

func TestQuestionArrayPrompt(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("settings.txt", []byte("currency=EUR\nlocale=fr\n"), 0600); err != nil {
		t.Fatal(err)
	}
	questions := []string{"Which \"currency\" in settings.txt?", "Which locale in settings.txt?"}
	base := []string{"brief", "--auto", "--answers-json"}
	args := append([]string{}, base...)
	for _, q := range questions {
		args = append(args, "--task", q)
	}
	var err error
	got := captureOutput(t, func() { err = Run(args) })
	if err != nil || strings.Count(got, "currency=EUR") != 1 || !strings.Contains(got, "For 1, 2") || !strings.Contains(got, "array of exactly 2") || strings.Contains(got, "Number each answer") {
		t.Fatal(got, err)
	}
	for _, q := range questions {
		raw, _ := json.Marshal(q)
		if !strings.Contains(got, string(raw)) {
			t.Fatal(got)
		}
	}
	guided := captureOutput(t, func() { err = Run(append(args, "--agent", "codex")) })
	if err != nil || guided != got {
		t.Fatal(guided, err)
	}
	stdin, status := runBinaryStdin(t, strings.Join(questions, "\r\n"), nil, append(base, "--tasks-stdin")...)
	if status != 0 || stdin != got {
		t.Fatal(status, stdin, got)
	}
	for _, extra := range [][]string{{"--task", "Check missing.txt"}, {"--tasks-stdin"}, {"--one-line"}, {"--max-chars", "250"}, {"--max-lines", "3"}, {"--task", "Bad \xff"}, {"--task", "Bad \x00"}} {
		bad := captureOutput(t, func() { err = Run(append(args, extra...)) })
		if err == nil || bad != "" {
			t.Fatal(extra, bad, err)
		}
	}
	for _, flag := range []string{"--tasks-stdin", "--answers-json"} {
		if err := Run([]string{"brief", flag, "settings.txt"}); err == nil {
			t.Fatal(flag)
		}
	}
}

func TestQuestionReply(t *testing.T) {
	var out strings.Builder
	if err := checkAnswers(strings.NewReader("[\n \"Å\", \"two\\nlines\"\n]"), &out, 2); err != nil || out.String() != "[\"Å\",\"two\\nlines\"]\n" {
		t.Fatal(err, out.String())
	}
	for _, invalid := range []string{"null", "{}", "[]", "[\"one\"]", "[1,2]", "[\"one\",null]", "[\"one\",\" \"]", "[\"one\",\"UNRESOLVED\"]", "[\"one\",\"two\"] more", "[\"one\",\"\xff\"]", strings.Repeat(" ", 1<<20) + "[\"one\",\"two\"]"} {
		out.Reset()
		if err := checkAnswers(strings.NewReader(invalid), &out, 2); err == nil || out.Len() != 0 {
			t.Fatal(err, out.Len())
		}
	}
	for _, args := range [][]string{{"0"}, {"9"}, {"2", "--task", "test"}, {"2", "file.txt"}} {
		if err := Run(append([]string{"brief", "--check-answers"}, args...)); err == nil {
			t.Fatal(args)
		}
	}
	got, code := runBinaryStdin(t, "[\"x\", \"y\"]", nil, "brief", "--check-answers", "2")
	if code != 0 || got != "[\"x\",\"y\"]\n" {
		t.Fatal(code, got)
	}
}

func TestAnswerUnicode(t *testing.T) {
	for _, input := range []string{`["\ud800"]`, `["\udc00"]`, `["\ud800\ud800"]`, `["\udc00\ud800"]`, `["\ud800z"]`} {
		var out strings.Builder
		if err := checkAnswers(strings.NewReader(input), &out, 1); err == nil || out.Len() > 0 {
			t.Fatal("accepted malformed Unicode", input)
		}
	}
	for _, input := range []string{`["\ud83d\ude00"]`, `["\\ud800"]`, `["�"]`, `["\ufffd"]`} {
		var out strings.Builder
		if err := checkAnswers(strings.NewReader(input), &out, 1); err != nil || out.String() != input+"\n" {
			t.Fatal(input, err)
		}
	}
}
