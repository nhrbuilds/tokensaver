package server

import (
	"strings"
	"testing"
)

func TestMixedJSONSelectors(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "settings.json", `{"in":"omit","is":"omit","service":{"port":321,"debug":"nested"},"debug":true,"limit":403,"extra":"omit"}`)
	for _, task := range []string{"What are service.port and debug in settings.json?", "Compare debug vs service.port in settings.json", "Read service.port, debug, and limit in settings.json", "Check field debug against service.port in settings.json", "Check service.port with top-level `debug` in settings.json"} {
		got, err := c.AutoBrief(t.Context(), task, false)
		if err != nil || !strings.Contains(got, `"/service/port"`) || !strings.Contains(got, `"/debug"`) || !strings.Contains(got, "321") || !strings.Contains(got, "true") || strings.Contains(got, "omit") || strings.Contains(got, "nested") || strings.Contains(got, "403") != strings.Contains(task, "limit") {
			t.Fatal(task, got, err)
		}
	}
	got, err := c.AutoBrief(t.Context(), "What is service.port in settings.json?", false)
	if err != nil || strings.Contains(got, "omit") || strings.Contains(got, "true") || !strings.Contains(got, "321") {
		t.Fatal(err, got)
	}
	// An unqualified code identifier can refer to a nested field. Retain
	// the whole file when its scope cannot be resolved safely.
	got, err = c.AutoBrief(t.Context(), "Check service.port with `debug` in settings.json", false)
	if err != nil || !strings.Contains(got, "nested") || !strings.Contains(got, "true") {
		t.Fatal(err, got)
	}
	for _, raw := range []string{`{"service":{"port":321},"debug":true,"debug":false}`, `{"service":{},"debug":true}`} {
		putBriefFile(t, c, "settings.json", raw)
		if got, err := c.AutoBrief(t.Context(), "Compare service.port and debug in settings.json", false); err == nil || got != "" {
			t.Fatal(got, err)
		}
	}
}

func TestJSONPointerMapPreservesValues(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "settings.json", "{\"api\":{\"limit\":12345678901234567890,\"regions\":[\n  \"east\", \"west\"\n]},\"debug\":false}")
	task := "Read api.limit, api.regions and debug in settings.json"
	got, err := c.AutoBrief(t.Context(), task, false)
	if err != nil || strings.Count(got, "settings.json") != 1 || !strings.Contains(got, "> {\"/api/limit\":12345678901234567890,\"/api/regions\":[\n>   \"east\", \"west\"\n> ],\"/debug\":false}") {
		t.Fatal(got, err)
	}
	c.Limits.Chars = 100
	if out, err := c.AutoBrief(t.Context(), task, false); out != "" || err == nil {
		t.Fatal(out, err)
	}
}
