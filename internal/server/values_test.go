package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
)

func TestSelectValues(t *testing.T) {
	c := autoFixture(t)
	const a = "key='hello'\n"
	const b = "s:\n  a b: [false, 2]\n"
	putBriefFile(t, c, "first.toml", a)
	putBriefFile(t, c, "second.yaml", b)
	args := []string{"second.yaml#/s/a%20b/1", "first.toml#/key", "./second.yaml#/s/a%20b/0"}
	var e analytics.Event
	got, err := c.SelectValues(analytics.WithEvent(t.Context(), &e), args)
	if err != nil || got != "[2,\"hello\",false]\n" || !e.Comparable || e.Original != int64(len(a+b)) || e.SavedCalls != 1 {
		t.Fatal(got, err, e)
	}
	input := CondenseInput{Op: "select", Name: "values", Args: args, Since: "view"}
	tag, body, ok := strings.Cut(viewText(t, c, input), "\n")
	if !ok || body != got || !validView(tag) {
		t.Fatal(tag, body)
	}
	input.Since = tag
	putBriefFile(t, c, "first.toml", a+"other=2\n")
	if text := viewText(t, c, input); text != "view unchanged\n" {
		t.Fatal(text)
	}
	putBriefFile(t, c, "first.toml", "key='new'\n")
	if text := viewText(t, c, input); !strings.HasSuffix(text, "[2,\"new\",false]\n") {
		t.Fatal(text)
	}
	putBriefFile(t, c, "first.toml", "other=1\n")
	if res, _, err := c.condense(t.Context(), input); err == nil || res != nil {
		t.Fatal(res, err)
	}
}

func TestSelectValuesFailures(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "secret.yaml", "ok: fine\npassword: sample-value-for-unit-test\n")
	putBriefFile(t, c, ".private.json", "{\"a\":1}")
	key := "config.json#/dev"
	for _, extra := range []string{"vs", "config.json#/api", "config.json#/missing", "config.json#/bad~", "config.json#/a%00", "config.json#/a#b", "config.json", "../config.json#/dev", "./.private.json#/a", "secret.yaml#/ok", "absent.ini#/cache/ttl"} {
		var e analytics.Event
		got, err := c.SelectValues(analytics.WithEvent(t.Context(), &e), []string{key, extra})
		if err == nil || got != "" || e.Comparable || e.SavedCalls != 0 {
			t.Errorf("%q: %q %v %+v", extra, got, err, e)
		}
	}
	if err := os.Symlink("config.json", filepath.Join(c.Root, "link.json")); err == nil {
		if _, err := c.SelectValues(t.Context(), []string{"link.json#/dev"}); err == nil {
			t.Fatal("followed link")
		}
	}
	for _, input := range []CondenseInput{{Path: "config.json"}, {Context: new(int)}, {Cache: true}, {Files: []CondenseFile{}}, {Match: "dev"}, {Since: "page"}, {Source: true}, {MaxChars: 5}, {Task: "extra"}, {StartLine: new(int)}} {
		input.Op, input.Name, input.Args = "select", "values", []string{key}
		if res, _, err := c.condense(t.Context(), input); err == nil || res != nil {
			t.Errorf("%+v: %v %v", input, res, err)
		}
	}
}

func TestINIManifestEvidence(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "cache.ini", "[region]\nttl=007\nextra=unrequested\n[other]\nttl=009\n")
	got, err := c.AutoBrief(t.Context(), "Compare cache.ini#/region/ttl and config.json#/dev", false)
	if err != nil || !strings.Contains(got, "/region/ttl") || !strings.Contains(got, "\"007\"") ||
		!strings.Contains(got, "false") || strings.Contains(got, "unrequested") || strings.Contains(got, "009") {
		t.Fatal(got, err)
	}
	if body, err := c.AutoBrief(t.Context(), "cache.ini#/missing/ttl", false); err == nil || body != "" {
		t.Fatal(body, err)
	}
}

func TestCompareSettings(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "m.json", "{\"a\":9007199254740993,\"b\":9007199254740992,\"c\":9007199254740993.0000,\"code\":\"\\u0061\",\"n\":1e5000}")
	putBriefFile(t, c, "other.toml", "code='a'\ntext='9007199254740993'\n")
	a, b, other := "m.json#/a", "m.json#/b", "other.toml#/text"
	got, err := c.SelectValues(t.Context(), []string{a, "vs", b, other, a, "vs", "m.json#/c", "m.json#/code", "vs", "other.toml#/code"})
	want := "[{\"equal\":false,\"left\":9007199254740993,\"right\":9007199254740992},\"9007199254740993\",{\"equal\":true,\"left\":9007199254740993,\"right\":9007199254740993.0000},{\"equal\":true,\"left\":\"\\u0061\",\"right\":\"a\"}]\n"
	if err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, test := range []struct {
		left, right string
		want        bool
	}{
		{"1e+3", "1000", true}, {"1e-30", "1e-31", false}, {"0", "-0.0", true}, {"\"3\"", "3", false}, {"null", "false", false}, {"true", "true", true},
	} {
		if ok, err := equalSettings(test.left, test.right); err != nil || ok != test.want {
			t.Errorf("%+v: %v %v", test, ok, err)
		}
	}
	for _, args := range [][]string{{"vs", a}, {a, "vs"}, {a, "vs", "vs", b}, {a, "vs", b, "vs", a}, {a, "vs", "m.json#/n"}, {a, b, a, b, a, b, a, b, a}} {
		if got, err := c.SelectValues(t.Context(), args); err == nil || got != "" {
			t.Errorf("%v returned %q %v", args, got, err)
		}
	}
	input := CondenseInput{Op: "select", Name: "values", Args: []string{a, "vs", other}}
	if text := viewText(t, c, input); !strings.Contains(text, "\"equal\":false") {
		t.Fatal(text)
	}
	input.MaxChars = 20
	if result, _, err := c.condense(t.Context(), input); result != nil || err == nil {
		t.Fatal("partial comparison", result, err)
	}
}

func TestSelectValuesProjectPath(t *testing.T) {
	c := autoFixture(t)
	a := CondenseInput{Op: "select", Name: "values", Args: []string{"config.json#/dev"}}
	for _, p := range []string{"", ".", c.Root} {
		a.Path = p
		if got := viewText(t, c, a); got != "[false]\n" {
			t.Fatal(p, got)
		}
	}
	for _, p := range []string{"other", "..", filepath.Dir(c.Root), c.Root + "/child/.."} {
		a.Path = p
		if result, _, err := c.condense(t.Context(), a); result != nil || err == nil {
			t.Errorf("unexpected project %q", p)
		}
	}
}
