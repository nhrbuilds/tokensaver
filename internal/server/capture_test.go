package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureViews(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "build.log", "setup\nstatus=failed count=017\n")
	in := CondenseInput{Op: "select", Name: "capture", Path: "build.log", Args: []string{`status=(\w+) count=(\d+)`}, Since: "view"}
	tag, body, ok := strings.Cut(viewText(t, c, in), "\n")
	if !ok || !validView(tag) || body != `[{"line":2,"values":["failed","017"]}]`+"\n" {
		t.Fatal(tag, body)
	}
	in.Since = tag
	putBriefFile(t, c, "build.log", "routine\nstatus=failed count=017\n")
	if got := viewText(t, c, in); got != "view unchanged\n" {
		t.Fatal(got)
	}
	putBriefFile(t, c, "build.log", "status=failed count=017\n")
	if got := viewText(t, c, in); !strings.Contains(got, `"line":1`) {
		t.Fatal(got)
	}
	putBriefFile(t, c, "build.log", "status=failed count=017\nstatus=failed count=017\n")
	if res, _, err := c.condense(t.Context(), in); err == nil || res != nil {
		t.Fatal(res, err)
	}
}

func TestCaptureConstraints(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "safe.log", "id=x\n")
	putBriefFile(t, c, "private.log", "id=x\npassword: sample-value-for-unit-test\n")
	putBriefFile(t, c, ".hidden", "id=x\n")
	for _, in := range []CondenseInput{
		{Path: "private.log"}, {Path: ".hidden"}, {Path: "../safe.log"}, {Path: "-"},
		{Match: "x"}, {Context: new(int)}, {StartLine: new(int)}, {Files: []CondenseFile{}},
		{Since: "page"}, {Task: "x"}, {Cache: true}, {MaxChars: 5}, {Source: true},
	} {
		if in.Path == "" {
			in.Path = "safe.log"
		}
		in.Op, in.Name, in.Args = "select", "capture", []string{"id=(.)"}
		if res, _, err := c.condense(t.Context(), in); err == nil || res != nil {
			t.Errorf("%+v gave %v %v", in, res, err)
		}
	}
	if os.Symlink("safe.log", filepath.Join(c.Root, "link.log")) == nil {
		if got, err := c.SelectCaptures(t.Context(), "link.log", []string{"id=(.)"}); err == nil || got != "" {
			t.Fatal(got, err)
		}
	}
	if label, ok := measuredTool([]byte(`{"op":"select","name":"capture"}`)); !ok || label != "capture" {
		t.Fatal(label, ok)
	}
}
