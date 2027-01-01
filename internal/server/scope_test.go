package server

import (
	"errors"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func TestEnclosingReferences(t *testing.T) {
	c := autoFixture(t)
	const source = "package main\n// Validator\nfunc validate(n int) int {\n if n<0 {\n  panic(\"negative delay\")\n }\n return n*1000\n}\nfunc unrelated(){}\n"
	putBriefFile(t, c, "validator.go", source)
	a := CondenseInput{Op: "refs", Name: "negative delay", Language: "go"}
	raw := viewText(t, c, a)
	if strings.Contains(raw, "return n") || !strings.Contains(raw, `in "validate"`) {
		t.Fatal(raw)
	}
	a.Source = true
	got := viewText(t, c, a)
	if !strings.HasPrefix(got, "\"validator.go\":2-8\n// Validator\nfunc validate") || !strings.Contains(got, "return n*1000") || strings.Contains(got, "unrelated") {
		t.Fatal(got)
	}
	a.Since = "view"
	tag, body, ok := strings.Cut(viewText(t, c, a), "\n")
	if !ok || body != got || !validView(tag) {
		t.Fatal(tag, body)
	}
	a.Since = tag
	if viewText(t, c, a) != "view unchanged\n" {
		t.Fatal("did not reuse exact view")
	}
	putBriefFile(t, c, "validator.go", strings.Replace(source, "1000", "1001", 1))
	if !strings.Contains(viewText(t, c, a), "return n*1001") {
		t.Fatal("reused stale scope")
	}
	a.Since = ""
	for _, op := range []string{"refs", "brief"} {
		blocked := c
		blocked.BatchOnly = true
		if r, _, err := blocked.condense(t.Context(), CondenseInput{Op: op, Name: a.Name, Source: true}); err == nil || r != nil {
			t.Fatal("available in batch-only mode", r)
		}
	}
	a.MaxLines = 2
	if r, _, err := c.condense(t.Context(), a); err == nil || r != nil {
		t.Fatal("clipped selection", r)
	}
	a.MaxLines = 0
	putBriefFile(t, c, "validator.go", strings.Replace(source, "// Validator", "// password=sample-value-for-unit-test", 1))
	if r, _, err := c.condense(t.Context(), a); !errors.Is(err, errSensitive) || r != nil {
		t.Fatal(err, r)
	}
}

func TestAutoEnclosingLiteral(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "routes.go", "package main\nfunc serve(){\n println(\"POST /v1/test.json\")\n println(93)\n}\nfunc unrelated(){}\n")
	for _, task := range []string{"Which functions contain `POST /v1/test.json`?", "Show code containing \"POST /v1/test.json\".", "find functions containing `POST /v1/test.json`"} {
		e := new(analytics.Event)
		b, err := c.AutoBrief(analytics.WithEvent(t.Context(), e), task, true)
		if err != nil || !strings.Contains(b, "println(93)") || strings.Contains(b, "unrelated") || e.Comparable {
			t.Fatal(err, b, e)
		}
		if !strings.Contains(viewText(t, c, CondenseInput{Op: "brief", Task: task}), "func serve") {
			t.Fatal(task)
		}
	}
	for _, task := range []string{"Which functions contain `x` in foo.go?", "Explain `placeOrder`", "Show functions containing `abc` and `def`"} {
		if _, ok := enclosingQuery(task); ok {
			t.Fatal(task)
		}
	}
	if got, err := c.AutoBrief(t.Context(), "Find code containing `unknown`", true); err == nil || got != "" {
		t.Fatal(err, got)
	}
}

func TestAutoEnclosingGroup(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "routes.go", "package main\nfunc common(){\n println(\"first path\")\n println(\"second path\")\n}\nfunc other(){println(\"second path\")}\nfunc unrelated(){}\n")
	putBriefFile(t, c, "values.json", "{\"cost\":45}\n")
	tasks := []string{"Find functions containing \"first path\"", "Show values.json", "Find functions containing \"second path\""}
	got, err := c.AgentBriefs(t.Context(), tasks, "")
	if err != nil || strings.Count(got, "func common") != 1 || strings.Count(got, "func other") != 1 || strings.Contains(got, "unrelated") || !strings.Contains(got, "For 1, 3") || !strings.Contains(got, "45") {
		t.Fatal(got, err)
	}
	mcp := viewText(t, c, CondenseInput{Op: "brief", Task: "1. " + tasks[0] + "\n2. " + tasks[2]})
	if strings.Count(mcp, "func common") != 1 || !strings.Contains(mcp, "func other") {
		t.Fatal(mcp)
	}
	tasks[2] = "Find functions containing \"absent\""
	if partial, err := c.AgentBriefs(t.Context(), tasks, ""); err == nil || partial != "" {
		t.Fatal(partial, err)
	}
}
