package server

import (
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func TestCombinedJSONRecheck(t *testing.T) {
	c := autoFixture(t)
	a := CondenseInput{Op: "json", Path: "config.json", Args: []string{"/dev", "/api/port"}, Since: "view"}
	tag, body, ok := strings.Cut(viewText(t, c, a), "\n")
	if !ok || !validView(tag) || body != `[false,12345678901234567890]` {
		t.Fatal(tag, body)
	}
	a.Since = tag
	putBriefFile(t, c, a.Path, `{"dev":false,"api":{"port":12345678901234567890},"note":1}`)
	if got := viewText(t, c, a); got != "view unchanged\n" {
		t.Fatal(got)
	}
	putBriefFile(t, c, a.Path, `{"dev":true,"api":{"port":12345678901234567890}}`)
	if got := viewText(t, c, a); !strings.HasSuffix(got, `[true,12345678901234567890]`) {
		t.Fatal(got)
	}
	putBriefFile(t, c, a.Path, `{"dev":false,"api":{}}`)
	if result, _, err := c.condense(t.Context(), a); err == nil || result != nil {
		t.Fatal(result, err)
	}
}

func TestCombinedJSONValidation(t *testing.T) {
	c := autoFixture(t)
	a := CondenseInput{Op: "json", Path: "config.json", Args: []string{"/dev", "/api/port"}}
	var e analytics.Event
	if _, _, err := c.condense(analytics.WithEvent(t.Context(), &e), a); err != nil || !e.Comparable || e.Original != int64(len(`{"api":{"port":12345678901234567890},"dev":false}`)) {
		t.Fatal(e, err)
	}
	for _, b := range []CondenseInput{
		{Op: a.Op, Path: a.Path, Args: a.Args, Pointer: "/dev"},
		{Op: a.Op, Path: a.Path, Args: []string{}},
		{Op: a.Op, Path: a.Path, Args: a.Args, MaxChars: 24},
		{Op: a.Op, Path: "../config.json", Args: a.Args},
	} {
		if result, _, err := c.condense(t.Context(), b); err == nil || result != nil {
			t.Fatal(b, result, err)
		}
	}
	c.BatchOnly = true
	if result, _, err := c.condense(t.Context(), a); err == nil || result != nil {
		t.Fatal(result, err)
	}
}
