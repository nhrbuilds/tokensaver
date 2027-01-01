package server

import (
	"errors"
	"strings"
	"testing"
)

func TestHelperDirection(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "helper.go", "package main\nfunc sendEmail(){println(422)}\n")
	putBriefFile(t, c, "caller.go", "package main\nfunc checkout(){placeOrder()}\n")
	for _, task := range []string{"Which functions does placeOrder call?", "Which helpers are used by placeOrder?", "What functions are called by placeOrder?", "Show methods called by placeOrder"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || !strings.Contains(got, "println(422)") || strings.Contains(got, "checkout") {
			t.Fatal(task, err, got)
		}
	}
	for _, task := range []string{"Which functions call placeOrder?", "List functions that call placeOrder", "Where is placeOrder used?", "Which helpers are used by placeOrder and who calls it?"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || strings.Contains(got, "println(422)") || !strings.Contains(got, "checkout") {
			t.Fatal(task, err, got)
		}
	}
}

func TestFileHelperEvidence(t *testing.T) {
	c := autoFixture(t)
	src := "package main\nfunc placeOrder(){sendEmail()}\n" + strings.Repeat("// unrelated content\n", 50) + "\nfunc sendEmail(){println(422)}\nfunc checkout(){placeOrder()}\n"
	putBriefFile(t, c, "source.go", src)
	putBriefFile(t, c, "other.go", "package main\nfunc sendEmail(){println(411)}\n")
	task := "Explain placeOrder and its helpers in source.go"
	for _, include := range []bool{true, false} {
		got, err := c.AutoBrief(t.Context(), task, include)
		if err != nil || !strings.Contains(got, "println(422)") || !strings.Contains(got, "checkout") || strings.Contains(got, "unrelated content") || strings.Contains(got, "411") || !strings.Contains(got, "in this file to depth 3") {
			t.Fatal(err, got)
		}
	}
	for _, q := range []string{"Explain placeOrder in source.go", "List all callers of placeOrder in source.go", "Explain placeOrder and helpers in source.go:2"} {
		got, err := c.AutoBrief(t.Context(), q, false)
		if err != nil || strings.Contains(got, "422") {
			t.Fatal(q, err, got)
		}
	}
	got, err := c.AutoBrief(t.Context(), "Explain the whole file source.go including placeOrder and helpers", false)
	if err != nil || !strings.Contains(got, "unrelated content") {
		t.Fatal(err, got)
	}
	c.Limits.Lines = 2
	if got, err := c.AutoBrief(t.Context(), task, false); got != "" || !errors.Is(err, errBriefBudget) {
		t.Fatal(got, err)
	}
	putBriefFile(t, c, "source.go", src+"// password=unit-test-credential\n")
	if got, err := c.AutoBrief(t.Context(), task, false); got != "" || !errors.Is(err, errSensitive) {
		t.Fatal(got, err)
	}
}
