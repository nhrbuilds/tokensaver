package server

import (
	"errors"
	"strings"
	"testing"
)

const reviewA = "diff --git a/dir/a.cfg b/dir/a.cfg\n--- a/dir/a.cfg\n+++ b/dir/a.cfg\n@@ -2 +2 @@\n-old\n+first\n@@ -90 +90 @@\n-x\n+last\n"
const reviewB = "diff --git a/b c b/b c\nold mode 100644\nnew mode 100755\n"

func TestAutoPatchSelection(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "review.patch", reviewA+reviewB)
	for _, tc := range []struct {
		task string
		a, b bool
	}{
		{"Review review.patch#dir/a.cfg", true, false},
		{"Explain review.patch#b%20c.", false, true},
		{"Compare review.patch#dir/a.cfg and review.patch#b%20c", true, true},
		{"Review review.patch and review.patch#dir/a.cfg", true, true},
		{"Review review.patch#dir/a.cfg and review.patch", true, true},
	} {
		prompt, err := c.AutoBrief(t.Context(), tc.task, true)
		if err != nil || strings.Contains(prompt, "+last") != tc.a || strings.Contains(prompt, "new mode") != tc.b {
			t.Fatal(tc, prompt, err)
		}
	}
	for _, task := range []string{"review.patch#", "review.patch#dir", "review.patch#%00", "review.patch#%3", "review.patch#../x", "review.patch#dir/a.cfg review.patch:1", "review.patch#dir/a.cfg missing.py"} {
		if got, err := c.AutoBrief(t.Context(), task, true); err == nil || got != "" {
			t.Fatal(task, got, err)
		}
	}
	q := CondenseInput{Op: "brief", Task: "Review review.patch#dir/a.cfg"}
	if got := viewText(t, c, q); strings.Contains(got, "new mode") || !strings.Contains(got, reviewA) {
		t.Fatal(got)
	}
	putBriefFile(t, c, "review.patch", strings.Replace(reviewA, "+last", "+++ b/fake.py", 1))
	if got, err := c.AutoBrief(t.Context(), "Explain fake.py in review.patch", true); err == nil || got != "" {
		t.Fatal("accepted false patch path", got)
	}
}

func TestSelectChanges(t *testing.T) {
	c := autoFixture(t)
	putBriefFile(t, c, "review.diff", reviewA+reviewB)
	q := CondenseInput{Op: "select", Name: "changes", Path: "review.diff", Args: []string{"dir/a.cfg"}}
	if got := viewText(t, c, q); got != "\"review.diff\"\nL1-9\n"+reviewA {
		t.Fatal(got)
	}
	q.Match = "last"
	want := "\"review.diff\"\n1/2 hunks matching \"last\"\nL1-3\n" + strings.Split(reviewA, "@@")[0] + "L7-9\n@@ -90 +90 @@\n-x\n+last\n"
	if got := viewText(t, c, q); got != want {
		t.Fatal(got)
	}
	q.Since = "page"
	q.MaxLines = 5
	var joined, first string
	for range 8 {
		page := viewText(t, c, q)
		tag, part, ok := strings.Cut(page, "\n")
		if !ok {
			t.Fatal(page)
		}
		joined += part
		if tag == "page end" {
			break
		}
		if first == "" {
			first = tag
		}
		q.Since = tag
	}
	if joined != want || first == "" {
		t.Fatal(joined)
	}
	q.Since = first
	for _, change := range []func(*CondenseInput){
		func(v *CondenseInput) { v.Match = "ast" },
		func(v *CondenseInput) { v.Args = []string{"b c"} },
		func(v *CondenseInput) { v.Source = true },
		func(v *CondenseInput) { v.Args = nil },
		func(v *CondenseInput) { v.Match = "first"; v.Args = []string{"dir/a.cfg", "b c"} },
	} {
		v := q
		change(&v)
		if r, _, err := c.condense(t.Context(), v); err == nil || r != nil {
			t.Fatal("accepted invalid request", v)
		}
	}
	putBriefFile(t, c, "review.diff", strings.Replace(reviewA, "+last", "+last2", 1))
	if r, _, err := c.condense(t.Context(), q); r != nil || err == nil {
		t.Fatal("stale page")
	}
	putBriefFile(t, c, "review.diff", strings.Replace(reviewA, "+first", "+password=sample-value-for-unit-test", 1))
	q.Since = ""
	if r, _, err := c.condense(t.Context(), q); r != nil || !errors.Is(err, errSensitive) {
		t.Fatal("secret in omitted hunk", err)
	}
}
