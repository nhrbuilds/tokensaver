package server

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/inspect"
)

func TestMultiAuto(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "parser.go", "package main\nfunc parse(){\n println(114)\n}\nfunc format(){\n println(115)\n}\nfunc Compare(){\n println(116)\n}\n")
	putBriefFile(t, c, "usage.go", "package main\n// parse and format\nfunc use(){parse();format()}\n")
	for _, task := range []string{
		"Compare parse and format", "Compare parse and format. Return only exact names.", "Compare parse with format.", "Explain `parse` and `format`.",
		"Compare the implementations of `parse` and `format`.", "How do parse() and format() differ?",
		"Compare `parse`, `format` and `parse`.",
	} {
		e := new(analytics.Event)
		got, err := c.AgentBriefs(analytics.WithEvent(t.Context(), e), []string{task}, "codex")
		if err != nil || !strings.HasSuffix(got, "\nTask\n"+task+"\n") || e.Comparable || e.SavedCalls != 0 {
			t.Fatal(task, err, got, e)
		}
		for _, frag := range []string{"println(114)", "println(115)", "// parse and format", "use(){parse();format()}", "\"parser.go\":2-7", "\"usage.go\":2-3"} {
			if strings.Count(got, frag) != 1 {
				t.Fatal(task, frag, got)
			}
		}
		if strings.Contains(got, "println(116)") {
			t.Fatal(got)
		}
	}
	if got, err := c.AutoBrief(t.Context(), "Compare `Compare` and `format`", false); err != nil || !strings.Contains(got, "println(116)") {
		t.Fatal(err, got)
	}
	for _, task := range []string{"Where are `parse` and `format` used?", "Which functions call `parse` and `format`?", "Find references to `format` and `parse`"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || strings.Contains(got, "println") || strings.Count(got, "use(){parse();format()}") != 1 || strings.Contains(got, task) {
			t.Fatal(task, err, got)
		}
	}
}

func TestAutoMultiHelperAndGroups(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "cancel.go", "package main\nfunc cancelOrder(){undoOrder();sendEmail()}\nfunc undoOrder(){println(470)}\nfunc sendEmail(){println(200)}\n")
	question := "Compare placeOrder and cancelOrder and their helpers."
	got := viewText(t, c, CondenseInput{Op: "brief", Task: "1. " + question + "\n2. Explain sendEmail and its helpers"})
	for _, frag := range []string{"For 1, 2", "func placeOrder", "func cancelOrder", "func undoOrder", "func sendEmail", "println(470)", "println(200)"} {
		if strings.Count(got, frag) != 1 {
			t.Fatal(frag, got)
		}
	}
	if strings.Contains(got, question) {
		t.Fatal(got)
	}
	if got, err := c.AutoBrief(t.Context(), "Compare placeOrder and cancelOrder in source.go", false); err != nil || strings.Contains(got, "println(470)") || !strings.Contains(got, "func placeOrder") {
		t.Fatal(err, got)
	}
}

func TestAutoMultiFailures(t *testing.T) {
	c := autoFixture(t)
	const task = "Compare placeOrder and sendEmail"
	for _, bad := range []string{task, "sendEmail placeOrder", "Compare `a` `b` `c` `d` `e` `f` `g` `h` `i`", "Where are placeOrder and missingMethod called?"} {
		if got, err := c.AutoBrief(t.Context(), bad, true); err == nil || got != "" {
			t.Fatal(bad, err, got)
		}
	}
	if got, err := c.AgentBriefs(t.Context(), []string{"Check notes.md", task}, ""); err == nil || got != "" {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "mail.go", "package main\nfunc sendEmail(){\n // password=unit-test-credential\n}\n")
	if got, err := c.AutoBrief(t.Context(), task, true); !errors.Is(err, errSensitive) || got != "" {
		t.Fatal(got, err)
	}
	if err := os.WriteFile(filepath.Join(c.Root, "mail.go"), []byte("package main\nfunc sendEmail(){}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c.Limits.Chars = 30
	if got, err := c.AutoBrief(t.Context(), task, true); !errors.Is(err, inspect.ErrBudget) || got != "" {
		t.Fatal(got, err)
	}
}

func TestQualifiedNames(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "proto.go", "package main\nfunc (s A) handle(){\n println(100)\n}\nfunc (s B) handle(){\n println(101)\n}\nfunc (s A) can_handle(){\n println(202)\n}\n")
	for _, task := range []string{"Compare `A.handle` and `A.can_handle`.", "Compare `A.handle` and `B.handle`.", "Compare `A.handle` and can_handle."} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || !strings.Contains(got, "println(100)") || !strings.Contains(got, "println(101)") || !strings.Contains(got, "final names only") || strings.Contains(task, "can_handle") != strings.Contains(got, "println(202)") {
			t.Fatal(task, err, got)
		}
	}
	if got, err := c.AutoBrief(t.Context(), "What is `api.port` in config.json?", false); err != nil || !strings.Contains(got, "1234567890") || strings.Contains(got, "final names") {
		t.Fatal(got, err)
	}
}

func TestMultiSourceQuoting(t *testing.T) {
	c := autoFixture(t)
	for _, marks := range []string{"", "```", "``` ~~~"} {
		putBriefFile(t, c, "mail.go", "package main\nfunc sendEmail(){\n // "+marks+"\n println(1)\n println(2)\n println(3)\n}\n")
		got, err := c.AutoBrief(t.Context(), "Compare placeOrder and sendEmail", false)
		if err != nil || !strings.Contains(got, "// "+marks+"\n") {
			t.Fatal(err, got)
		}
		want := "\n```\n"
		if marks != "" {
			want = "\n~~~\n"
		}
		if marks == "``` ~~~" {
			want = "\n> \"mail.go\""
		}
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
}

func TestCompareConcreteBehavior(t *testing.T) {
	c := autoFixture(t)
	const src = `allowed = [
    "yes", "y"
]
unrelated = ["discard"]

def first(x):
    return _first(x)

def _first(x):
    return check(x)

def check(x):
    return x in allowed

def second(x):
    return x == "yes"

def other():
    return "not part of either"
`
	putBriefFile(t, c, "ops.py", src)
	task := "Compare `first` and `second` on y."
	for _, prompt := range []bool{true, false} {
		if got, err := c.AutoBrief(t.Context(), task, prompt); err == nil || got != "" || !strings.Contains(err.Error(), "--trace-inputs") {
			t.Fatal(got, err)
		}
	}
	if got, err := c.AutoBrief(t.Context(), "1. Check notes.md\n2. "+task, false); err == nil || got != "" {
		t.Fatal(got, err)
	}
	got := viewText(t, c, CondenseInput{Op: "brief", Task: task, Source: true})
	c.TraceInputs = true
	if draft, err := c.AgentBriefs(t.Context(), []string{task}, "codex"); err != nil || !strings.Contains(draft, "allowed = [") {
		t.Fatal(draft, err)
	}
	for _, want := range []string{"allowed = [", `"yes", "y"`, "return x in allowed", "return check(x)", "def second", "def first", "def _first", "def check"} {
		if strings.Count(got, want) != 1 {
			t.Fatal(want, got)
		}
	}
	if strings.Contains(got, "discard") || strings.Contains(got, "not part") {
		t.Fatal(got)
	}
	// Plain source comparisons keep the smaller declaration + mentions view.
	if got, err := c.AutoBrief(t.Context(), "Compare first and second", false); err != nil || strings.Contains(got, "allowed = [") || strings.Contains(got, "return check(x)") {
		t.Fatal(err, got)
	}
	putBriefFile(t, c, "ops.py", strings.Replace(src, `"yes", "y"`, `"yes", "y" # password=unit-test-credential`, 1))
	if got, err := c.AutoBrief(t.Context(), task, true); got != "" || !errors.Is(err, errSensitive) {
		t.Fatal(err, got)
	}
}
