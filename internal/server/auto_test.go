package server

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/condense"
)

func autoFixture(t *testing.T) Config {
	t.Helper()
	c := Config{Root: t.TempDir(), Limits: condense.Limits{Chars: 8000, Lines: 200}, InspectTools: true}
	for path, text := range map[string]string{
		"source.go":      "package main\nfunc placeOrder(){sendEmail()}\n",
		"config.json":    `{"api":{"port":12345678901234567890},"dev":false}`,
		"duplicate.json": `{"a":{"b":1,"b":2}}`,
		"changes.diff":   "--- a/new.txt\n+++ b/new.txt\n-old\n+new\n",
		"run.log":        strings.Repeat("INFO record\n", 600) + "WARNING check data\nERROR provider busy\n",
		"notes.md":       strings.Repeat("word\n", 32),
		"private.txt":    "password=sample-value-for-unit-test\n",
		".hidden.txt":    "hidden",
		"invalid.txt":    "\x00",
	} {
		if err := os.WriteFile(filepath.Join(c.Root, path), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestAutoEvidence(t *testing.T) {
	c := autoFixture(t)
	for task, want := range map[string]string{
		"Check source.go and run.log.":     "ERROR provider busy",
		"Where is sendEmail called?":       "placeOrder",
		"What is api.port in config.json?": "12345678901234567890",
		"Review new.txt in changes.diff.":  "only present in patch",
		"Explain ./source.go.":             "func placeOrder",
	} {
		got, err := c.AutoBrief(t.Context(), task, true)
		if err != nil || !strings.Contains(got, want) || !strings.HasSuffix(got, "Task\n"+task+"\n") {
			t.Errorf("%s: %q %v", task, got, err)
		}
	}
	e := new(analytics.Event)
	task := "Check run.log and source.go, then run.log."
	res, _, err := c.condense(analytics.WithEvent(t.Context(), e), CondenseInput{Op: "brief", Task: task})
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprint(res.Content[0])
	if strings.Contains(body, task) || strings.Count(body, "run.log") != 1 || !strings.Contains(body, "WARNING check data") || e.SavedCalls != 1 || e.Original < 6000 {
		t.Fatal(body, *e)
	}
	if _, _, err := c.condense(t.Context(), CondenseInput{Op: "brief", Task: task, MaxLines: 1}); !errors.Is(err, errBriefBudget) {
		t.Fatalf("budget: %v", err)
	}
}

func TestAutoRefuses(t *testing.T) {
	c := autoFixture(t)
	for _, task := range []string{"", "Fix this", "../source.go", "source.go .hidden.txt", "source.go missing.md", "sendEmail placeOrder", "changes.diff absent.txt", "invalid.txt", "private.txt", "a.b in duplicate.json", "notes.md:33", "notes.md:0", "source.go:2 /tmp/source.go"} {
		if text, err := c.AutoBrief(t.Context(), task, true); err == nil || text != "" {
			t.Errorf("accepted %q: %q", task, text)
		}
	}
	if err := os.Symlink("source.go", filepath.Join(c.Root, "link.go")); err == nil {
		if _, err := c.AutoBrief(t.Context(), "link.go", false); err == nil {
			t.Error("followed a symlink")
		}
	}
}

func TestAutoLocations(t *testing.T) {
	c := autoFixture(t)
	got, err := c.AutoBrief(t.Context(), "See notes.md:13:7 and notes.md:10.", false)
	if err != nil || !strings.Contains(got, "5: word") || !strings.Contains(got, "18: word") || strings.Count(got, "word") != 14 {
		t.Fatalf("%s %v", got, err)
	}
	got, err = c.AutoBrief(t.Context(), "notes.md:13 and notes.md", false)
	if err != nil || strings.Count(got, "word") != 32 {
		t.Fatalf("%s %v", got, err)
	}
}

func TestAutoExactDeclaration(t *testing.T) {
	c := autoFixture(t)
	long := strings.Repeat("// unrelated code\n", 350)
	for _, file := range []struct{ path, body, call string }{
		{"logic.go", "package app\nfunc hasStock(q int) bool {return q > 0}", "var active = hasStock(3)"},
		{"logic.ts", "export function hasStock(q: number) {\n if (q>0) return true;\n return false;\n}", "hasStock(3);"},
		{"logic.py", "def hasStock(q):\n    return q > 0", "hasStock(3)"},
	} {
		padding := long
		if file.path == "logic.py" {
			padding = strings.ReplaceAll(long, "//", "#")
		}
		for _, ambiguous := range []bool{false, true} {
			data := file.body + "\n" + padding
			if ambiguous {
				data += file.call
			}
			if err := os.WriteFile(filepath.Join(c.Root, file.path), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := c.AutoBrief(t.Context(), "Read hasStock in "+file.path, false)
			if err != nil {
				t.Fatalf("%s: %v", file.path, err)
			}
			if !strings.Contains(got, "return") || !strings.Contains(got, "literal mentions of hasStock") || strings.Contains(got, "unrelated code") && !ambiguous || ambiguous && !strings.Contains(got, file.call) {
				t.Fatalf("%s: %s", file.path, got)
			}
		}
	}
}

func TestGroupedEvidence(t *testing.T) {
	c := autoFixture(t)
	e := new(analytics.Event)
	tasks := []string{"Check source.go and run.log", "Explain source.go", "Inspect run.log"}
	got, err := c.AgentBriefs(analytics.WithEvent(t.Context(), e), tasks, "codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{"For 1, 2\nFile \"source.go\"", "For 1, 3\nFile \"run.log\"", "1. Check source.go and run.log", "3. Inspect run.log", "ERROR provider busy"} {
		if strings.Count(got, fragment) != 1 {
			t.Errorf("expected %q once in %q", fragment, got)
		}
	}
	var wantBytes int64
	for _, path := range []string{"source.go", "run.log"} {
		info, err := os.Stat(filepath.Join(c.Root, path))
		if err != nil {
			t.Fatal(err)
		}
		wantBytes += info.Size()
	}
	if !e.Comparable || e.SavedCalls != 1 || e.Original != wantBytes {
		t.Fatalf("count each file once: %+v", e)
	}
	e = new(analytics.Event)
	got, err = c.AgentBriefs(analytics.WithEvent(t.Context(), e), []string{"api.port in config.json", "Read config.json", "Where is sendEmail called?"}, "")
	if err != nil || strings.Count(got, "12345678901234567890") != 2 || strings.Count(got, "dev") != 1 || !strings.Contains(got, "placeOrder") || e.Comparable {
		t.Fatalf("distinct views: %s %v %+v", got, err, e)
	}
}

func TestGroupedFailClosed(t *testing.T) {
	c := autoFixture(t)
	for _, tasks := range [][]string{nil, make([]string, 9), {"source.go", "missing.go"}, {"run.log", "private.txt"}, {"source.go", "invalid.txt"}, {"run.log", ""}} {
		if got, err := c.AgentBriefs(t.Context(), tasks, ""); got != "" || err == nil {
			t.Fatalf("tasks %v: %s %v", tasks, got, err)
		}
	}
	tasks := []string{"source.go", "run.log"}
	got, err := c.AgentBriefs(t.Context(), tasks, "claude")
	if err != nil {
		t.Fatal(err)
	}
	c.Limits.Chars = len([]rune(got)) - 1
	if got, err := c.AgentBriefs(t.Context(), tasks, "claude"); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatalf("joint budget: %s %v", got, err)
	}
}

func TestGroupedMCPAndJSON(t *testing.T) {
	c := autoFixture(t)
	if err := os.WriteFile(filepath.Join(c.Root, "settings.json"), []byte(
		"{\"a\":{\"x\":41},\"b\":{\"y\":99},\"other\":\""+strings.Repeat("z", 10000)+"\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	input := CondenseInput{Op: "brief", Task: "1. Compare a.x and b.y in settings.json\n2. Inspect b.y in settings.json"}
	r, _, err := c.condense(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	text := fmt.Sprint(r.Content[0])
	if !strings.Contains(text, "For 1, 2") || strings.Count(text, "99") != 1 || !strings.Contains(text, "41") || strings.Contains(text, "other") || strings.Contains(text, "Compare") {
		t.Fatalf("incorrect grouping: %s", text)
	}
	for _, task := range []string{"1. Check run.log\n3. Inspect source.go", "1. Check run.log\n2. Inspect missing.txt", "Compare a.x and b.missing in settings.json"} {
		if out, err := c.AutoBrief(t.Context(), task, false); err == nil || out != "" {
			t.Errorf("partial evidence: %q %v", out, err)
		}
	}
}

func TestAutoFocusedBlocks(t *testing.T) {
	c := autoFixture(t)
	const head = "package example\nfunc load() string {\n return \"once\"\n}\n"
	const tail = "func renderPage() { load() }\n"
	pad := strings.Repeat("// unneeded\n", 80)
	for _, marker := range []string{"", "@@L5-6", "\x60\x60\x60", "\x60\x60\x60 ~~~"} {
		data := head + pad + "// " + marker + "\n\n" + tail
		if err := os.WriteFile(filepath.Join(c.Root, "actions.go"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		body, err := c.AutoBrief(t.Context(), "Compare load() and renderPage in actions.go", true)
		if err != nil || strings.Count(body, "once") != 1 || strings.Count(body, "load()") != 3 || !strings.Contains(body, "func renderPage") {
			t.Fatalf("%v %s", err, body)
		}
		switch marker {
		case "":
			if !strings.Contains(body, "@@L87-87") || strings.Contains(body, "unneeded") {
				t.Fatal(body)
			}
		case "@@L5-6":
			if strings.Contains(body, "@@L") || !strings.Contains(body, "\x60\x60\x60L87-87") {
				t.Fatal(body)
			}
		case "\x60\x60\x60":
			if !strings.Contains(body, "~~~L2-4") {
				t.Fatal(body)
			}
		default:
			if !strings.Contains(body, "unneeded") {
				t.Fatal("full file fallback required")
			}
		}
		got, err := c.AutoBrief(t.Context(), "Read the whole file actions.go and explain load()", false)
		if err != nil || !strings.Contains(got, "unneeded") {
			t.Fatalf("unexpected partial file: %q %v", got, err)
		}
	}
}

func TestAutoMultipleSourceFiles(t *testing.T) {
	c := autoFixture(t)
	for _, path := range []string{"left.go", "right.go"} {
		body := "package a\nfunc ReadValue() string {return " + fmt.Sprintf("%q", path) + "}\n" + strings.Repeat("// padding\n", 100)
		if err := os.WriteFile(filepath.Join(c.Root, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	task := "Compare ReadValue in left.go and right.go"
	body, err := c.AutoBrief(t.Context(), task, false)
	if err != nil || strings.Count(body, "func ReadValue") != 2 || strings.Contains(body, "padding") {
		t.Fatalf("%s: %v", body, err)
	}
	c.Limits.Lines = 4
	if got, err := c.AutoBrief(t.Context(), task, false); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatalf("%s %v", got, err)
	}
}

func TestAutoDefinitionWithoutFile(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "one.go", "package app\nfunc (c Client) sendEmail() {\n println(101)\n}\nfunc ignore(){}\n// sendEmail is deprecated\n")
	putBriefFile(t, c, "two.go", "package app\nfunc (s Stub) sendEmail() {\n println(202)\n}\n")
	got, err := c.AutoBrief(t.Context(), "How does sendEmail work?", false)
	if err != nil || strings.Contains(got, "ignore") {
		t.Fatal(got, err)
	}
	for _, want := range []string{"println(101)", "println(202)", "sendEmail is deprecated", "func placeOrder", "one.go\":2-4", "two.go"} {
		if strings.Count(got, want) != 1 {
			t.Fatalf("expected %q once in %s", want, got)
		}
	}
	got, err = c.AutoBrief(t.Context(), "Where is sendEmail called?", false)
	if err != nil || !strings.Contains(got, "placeOrder") || strings.Contains(got, "println") {
		t.Fatal(got, err)
	}
	c.Limits.Lines = 4
	if got, err := c.AutoBrief(t.Context(), "Explain sendEmail", false); err == nil || got != "" {
		t.Fatal(got, err)
	}
	c.Limits.Lines = 200
	putBriefFile(t, c, "password.go", "package app\nfunc sendEmail(){\n // password=unit-test-credential\n}\n")
	if got, err := c.AutoBrief(t.Context(), "Fix sendEmail", false); !errors.Is(err, errSensitive) || got != "" {
		t.Fatal(got, err)
	}
}

func TestHelperSelection(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "helper.go", "package app\nfunc sendEmail(){println(422)}\n")
	putBriefFile(t, c, "caller.go", "package app\nfunc checkout(){placeOrder()}\n")
	for _, task := range []string{"Explain placeOrder and its helpers", "What does placeOrder call?", "Show the call chain for placeOrder", "List the callees of placeOrder", "For placeOrder called with 2, list the functions that check stock."} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || !strings.Contains(got, "println(422)") || strings.Contains(got, "checkout") || strings.Contains(got, task) {
			t.Fatal(task, err, got)
		}
	}
	for _, task := range []string{"Where is placeOrder called?", "List functions that call placeOrder", "Explain placeOrder", "Who calls the helper placeOrder?"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || strings.Contains(got, "println(422)") || !strings.Contains(got, "checkout") {
			t.Fatal(task, err, got)
		}
	}
	putBriefFile(t, c, "helper.go", "package app\n// ```\nfunc sendEmail(){println(422)}\n")
	got, err := c.RelatedBrief(t.Context(), "go", "placeOrder", 1, "why")
	if err != nil || !strings.Contains(got, "\n~~~\n") || !strings.HasSuffix(got, "\nTask\nwhy\n") {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "helper.go", "package app\n// ```\n// ~~~\nfunc sendEmail(){println(422)}\n")
	got, err = c.RelatedBrief(t.Context(), "go", "placeOrder", 1, "")
	if err != nil || !strings.Contains(got, "> // ~~~") {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "helper.go", "package app\nfunc sendEmail(){\n // password=unit-test-credential\n}\n")
	if got, err := c.RelatedBrief(t.Context(), "go", "placeOrder", 1, ""); !errors.Is(err, errSensitive) || got != "" {
		t.Fatal(got, err)
	}
	if got, err := c.AutoBrief(t.Context(), "Explain placeOrder and its helpers", false); !errors.Is(err, errSensitive) || got != "" {
		t.Fatal(got, err)
	}
}

func TestSharedHelperQuestions(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "emails.go", "package app\nfunc cancelOrder(){sendEmail()}\nfunc sendEmail(){encodeBody()}\nfunc encodeBody(){formatDate()}\nfunc formatDate(){zoneOffset()}\nfunc zoneOffset(){println(317)}\n")
	tasks := []string{"Explain placeOrder and its helpers", "Check config.json", "Explain cancelOrder and its helpers", "Explain sendEmail and its helpers"}
	result, err := c.AgentBriefs(t.Context(), tasks, "codex")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"For 1, 3, 4\n", "For 2\n", "func placeOrder", "func cancelOrder", "func sendEmail", "func encodeBody", "func formatDate", "func zoneOffset", "zoneOffset (depth 3)", "println(317)"} {
		if strings.Count(result, s) != 1 {
			t.Fatalf("expected exactly one %q in %s", s, result)
		}
	}
	for _, task := range tasks {
		if strings.Count(result, task) != 1 {
			t.Fatal(result)
		}
	}
	// Every entry must be found. The first matching symbol alone is insufficient.
	if got, err := c.AgentBriefs(t.Context(), append(tasks, "Trace the helpers of missingMethod"), ""); got != "" || err == nil || !strings.Contains(err.Error(), "missingMethod") {
		t.Fatal(got, err)
	}
	c.Limits.Chars = 150
	if got, err := c.AgentBriefs(t.Context(), tasks, ""); got != "" || err == nil {
		t.Fatal(got, err)
	}
}
