package server

import (
	"errors"
	"strings"
	"testing"
)

func TestLocalCallerEvidence(t *testing.T) {
	c := autoFixture(t)
	src := "package shop\nfunc checkout(){\n n:=1\n if n>0 {\n sendEmail()\n }\n}\n" + strings.Repeat("// unrelated text\n", 80) + "\nfunc comment(){\n // sendEmail()\n}\n"
	putBriefFile(t, c, "helpers.go", src)
	putBriefFile(t, c, "private.go", "package shop\nfunc sendEmail(){panic(4451)}\n")
	for _, q := range []string{"Find calls to sendEmail in helpers.go", "Which functions call sendEmail in helpers.go?", "Where is sendEmail used in helpers.go?", "In helpers.go, who calls sendEmail?", "List callers of sendEmail in helpers.go", "Which functions in helpers.go call sendEmail?", "List functions that call sendEmail() in helpers.go"} {
		for _, withTask := range []bool{false, true} {
			got, err := c.AutoBrief(t.Context(), q, withTask)
			if err != nil || !strings.Contains(got, "with enclosing code") || !strings.Contains(got, "func checkout(){\n n:=1") || !strings.Contains(got, "func comment()") || strings.Contains(got, "unrelated") || strings.Contains(got, "4451") || strings.Count(got, "sendEmail()") < 2 {
				t.Fatal(q, got, err)
			}
		}
	}
	for _, q := range []string{"Explain sendEmail in helpers.go", "Where is sendEmail used in the whole file helpers.go?", "Who calls sendEmail and missingCall in helpers.go?", "List indirect callers of sendEmail in helpers.go", "Which functions does sendEmail call in helpers.go?", "Which functions call sendEmail in helpers.go:5?"} {
		got, err := c.AutoBrief(t.Context(), q, false)
		if err != nil || strings.Contains(got, "with enclosing code") || !strings.Contains(q, ":5") && !strings.Contains(got, "unrelated") {
			t.Fatal(q, got, err)
		}
	}
	q := "Which methods call sendEmail in helpers.go?"
	c.RelatedLimits = c.Limits
	c.Limits.Lines = 2
	if got, err := c.AutoBrief(t.Context(), q, false); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatal(got, err)
	}
	if _, err := c.AutoBrief(t.Context(), q, true); err != nil {
		t.Fatal(err)
	}
	putBriefFile(t, c, "helpers.go", src+"// password=unit-test-credential\n")
	if got, err := c.AutoBrief(t.Context(), q, true); got != "" || !errors.Is(err, errSensitive) {
		t.Fatal(got, err)
	}
}

func TestLocalCallerMultiFile(t *testing.T) {
	c := autoFixture(t)
	for _, name := range []string{"app", "server"} {
		putBriefFile(t, c, name+".py", "def "+name+"():\n    connect_db()\n    log_error()\n"+strings.Repeat("# other lines\n", 150))
	}
	got, err := c.AutoBrief(t.Context(), "Which functions call connect_db and log_error in app.py and server.py?", false)
	if err != nil || strings.Count(got, "with enclosing code") != 2 || strings.Count(got, "connect_db()") != 2 || !strings.Contains(got, "def app(") || !strings.Contains(got, "def server(") || strings.Contains(got, "other lines") {
		t.Fatal(got, err)
	}
}
