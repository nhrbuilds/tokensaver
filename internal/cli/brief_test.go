package cli

import (
	"os"
	"strings"
	"testing"
)

func TestBriefCLI(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	for path, body := range map[string]string{
		"test.log": "=== RUN   Test_0001\n=== RUN   Test_0002\nfailure detail\n--- FAIL: Test_0003\n",
		"source":   "first\nline two\nneedle\nline four\nlast\n",
		"other":    "unrelated but requested\n",
		"binary":   "bad\x00",
	} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	out := captureOutput(t, func() {
		err = Run([]string{"brief", "--test-log", "test.log", "--match", "needle", "--context", "1", "--include", "other", "--task", "Find the cause", "source"})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"Test_[0001..0002]", "> failure detail\n> --- FAIL: Test_0003", "2- line two\n> 3: needle\n> 4- line four", "> unrelated but requested", "\nTask\nFind the cause\n"} {
		if !strings.Contains(out, part) {
			t.Errorf("missing %q in %q", part, out)
		}
	}
	if strings.Contains(out, "> first") || strings.Contains(out, "> last") {
		t.Fatal(out)
	}

	for _, args := range [][]string{
		{}, {"--match", "x", "--include", "source"}, {"--context", "2", "source"},
		{"source", "missing"}, {"source", "binary"}, {"source", "source"}, {"."},
		{"--match", "", "source"}, {"--max-chars", "104", "other"}, {"--max-lines", "2", "source"},
		{"--test-log", "test.log", "--max-chars", "20"}, {"--max-chars", "-1", "other"},
	} {
		out := captureOutput(t, func() { err = Run(append([]string{"brief"}, args...)) })
		if err == nil || out != "" {
			t.Errorf("%v got %q, %v", args, out, err)
		}
	}
}

func TestAgentGuidance(t *testing.T) {
	tempProject(t)
	for agent, word := range map[string]string{"codex": "tokensaver brief", "claude": "Grep", "opencode": "tools.tokensaver.condense"} {
		var err error
		out := captureOutput(t, func() { err = Run([]string{"rules", "--agent", agent, "--print"}) })
		if err != nil || !strings.Contains(out, word) || strings.Contains(out, rulesMarkerStart) {
			t.Fatalf("%s: %s %v", agent, out, err)
		}
		path := "custom-" + agent + ".md"
		if err := os.WriteFile(path, []byte("Keep this\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := Run([]string{"rules", "--agent", agent, "--file", path, "--yes"}); err != nil {
				t.Fatal(err)
			}
		}
		data, err := os.ReadFile(path)
		if err != nil || strings.Count(string(data), out) != 1 || !strings.HasPrefix(string(data), "Keep this\n") {
			t.Fatal(string(data), err)
		}
	}
	for _, path := range []string{"AGENTS.md", "CLAUDE.md"} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("--print wrote %s", path)
		}
	}
}

func TestLightweightProfiles(t *testing.T) {
	tempProject(t)
	for _, agent := range agents {
		var err error
		got := captureOutput(t, func() { err = configCommand([]string{agent, "--stdio", "--batch-only"}) })
		if err != nil || !strings.Contains(got, "--batch-only") || !strings.Contains(got, "--no-cache") || strings.Contains(got, "--inspect") || strings.Contains(got, "--allow-shell") {
			t.Errorf("%s: %s %v", agent, got, err)
		}
	}
	for _, args := range [][]string{{"codex", "--batch-only"}, {"all", "--tray", "--batch-only"}, {"claude", "--auto", "--batch-only"}} {
		if err := configCommand(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestBriefAutoCLI(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("help.md", []byte("Guide\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"brief", "--auto", "--task", "Explain help.md"}) })
	if err != nil || !strings.Contains(got, "Guide") || !strings.HasSuffix(got, "Task\nExplain help.md\n") {
		t.Fatalf("%q %v", got, err)
	}
	for _, args := range [][]string{{}, {"--task", "Explain help.md", "help.md"}, {"--task", "Explain help.md", "--match", "foo"}, {"--task", "Read help.md and absent.md"}} {
		got := captureOutput(t, func() { err = Run(append([]string{"brief", "--auto"}, args...)) })
		if err == nil || got != "" {
			t.Fatalf("unexpected selection for %v: %q %v", args, got, err)
		}
	}
}

func TestAutoClientPrompts(t *testing.T) {
	tempProject(t)
	if err := os.WriteFile("data.txt", []byte("details\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"codex", "claude", "opencode", "other"} {
		var err error
		got := captureOutput(t, func() { err = Run([]string{"brief", "--auto", "--agent", agent, "--task", "Inspect data.txt"}) })
		if agent == "other" {
			if err == nil || got != "" {
				t.Fatalf("unknown client: %s %v", got, err)
			}
			continue
		}
		if err != nil || !strings.Contains(got, "details") || strings.Contains(got, "Verify your answer") != (agent == "codex") {
			t.Fatalf("%s: %s %v", agent, got, err)
		}
	}
}

func TestRepeatedTaskFlag(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("a.txt", []byte("shared\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	args := []string{"brief", "--task", "Explain a.txt", "--task", "Read a.txt"}
	got := captureOutput(t, func() { err = Run(append(args, "--auto")) })
	if err != nil || strings.Count(got, "shared") != 1 || !strings.Contains(got, "2. Read a.txt") {
		t.Fatalf("%q %v", got, err)
	}
	got = captureOutput(t, func() { err = Run(append(args, "a.txt")) })
	if err == nil || got != "" {
		t.Fatalf("silent overwrite: %q %v", got, err)
	}
}

func TestOneLineBrief(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("settings.txt", []byte("locale=fr\ncurrency=EUR"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"brief", "--auto", "--one-line", "--task", "Which locale in settings.txt?", "--task", "Which currency in settings.txt?"}
	var err error
	out := captureOutput(t, func() { err = Run(args) })
	if err != nil || !strings.Contains(out, "exactly 2 lines") || !strings.Contains(out, "UNRESOLVED") {
		t.Fatalf("%s %v", out, err)
	}
	for _, bad := range [][]string{args[:5], append(args, "--max-lines", "12")} {
		got := captureOutput(t, func() { err = Run(bad) })
		if err == nil || got != "" {
			t.Fatalf("partial %q %v", got, err)
		}
	}
}

func TestBriefFollowLocations(t *testing.T) {
	tempProject(t)
	for path, body := range map[string]string{"run.log": "policy.ts:1: error", "policy.ts": "const limit = 7;"} {
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	got := captureOutput(t, func() { err = Run([]string{"brief", "--auto", "--follow-locations", "--task", "Explain run.log"}) })
	if err != nil || !strings.Contains(got, "1: const limit = 7;") {
		t.Fatal(got, err)
	}
	got = captureOutput(t, func() { err = Run([]string{"brief", "--follow-locations", "run.log"}) })
	if err == nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestBriefRelated(t *testing.T) {
	tempProject(t)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	if err := os.WriteFile("app.go", []byte("package app\nfunc start(){step[int]()}\nfunc step[T any](){\n"+strings.Repeat("// record\n", 350)+"println(371)\n}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var err error
	for depth := range 2 {
		got := captureOutput(t, func() {
			err = Run([]string{"brief", "--lang", "go", "--related", "start", "--task", "Check logic", "--depth", []string{"0", "1"}[depth]})
		})
		if err != nil || !strings.Contains(got, "func start()") || strings.Contains(got, "371") != (depth == 1) || !strings.HasSuffix(got, "\nTask\nCheck logic\n") {
			t.Fatal(err, len(got))
		}
	}
	task := "Explain `start` and its helpers"
	auto := captureOutput(t, func() { err = Run([]string{"brief", "--auto", "--task", task}) })
	if err != nil || !strings.Contains(auto, "371") {
		t.Fatal(err, len(auto))
	}
	for _, args := range [][]string{
		{"--auto", "--task", task, "--max-lines", "300"},
		{"--related", "start", "--max-lines", "300"}, {"--related", "start", "--max-chars", "30"}, {"--related", "start", "--depth", "7"}, {"--related", "start", "--auto"}, {"--related", "start", "app.go"}, {"--related", "", "app.go"}, {"--depth", "3", "app.go"}, {"--lang", "go", "app.go"}, {"--related", "start", "--task", "A", "--task", "B"},
	} {
		got := captureOutput(t, func() { err = Run(append([]string{"brief"}, args...)) })
		if err == nil || got != "" {
			t.Fatal(args, err, len(got))
		}
	}
}
