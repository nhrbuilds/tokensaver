package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/analytics"
	"tokensaver/internal/analyze"
	"tokensaver/internal/inspect"
)

func TestPackFile(t *testing.T) {
	c := autoFixture(t)
	c.NoCache = true
	raw := strings.Repeat("customer order row\r\n", 500) + "last"
	putBriefFile(t, c, "rows.txt", raw)
	q := CondenseInput{Op: "pack", Path: "rows.txt"}
	got := viewText(t, c, q)
	if s, err := analyze.UnpackText(got); err != nil || s != raw || len(got) > 300 {
		t.Fatal(err, got)
	}
	e := new(analytics.Event)
	if r, _, err := c.condense(analytics.WithEvent(t.Context(), e), q); r == nil || err != nil || !e.Comparable || e.Original != int64(len(raw)) {
		t.Fatal(r, e, err)
	}
	for _, a := range []CondenseInput{
		{Path: "../escape"}, {Path: "rows.txt", Match: "absent"}, {Path: "rows.txt", Cache: true}, {Path: "rows.txt", Since: "view"},
		{Path: "rows.txt", MaxChars: 20}, {Path: "private.txt"}, {Path: "invalid.txt"}, {Path: "."},
	} {
		a.Op = "pack"
		if r, _, err := c.condense(t.Context(), a); err == nil || r != nil || a.Path == "private.txt" && !errors.Is(err, errSensitive) || a.MaxChars > 0 && !errors.Is(err, inspect.ErrBudget) {
			t.Fatal(r, err, a)
		}
	}
	putBriefFile(t, c, "rows.txt", "changed\n")
	if viewText(t, c, q) != "changed\n" {
		t.Fatal("stale read")
	}
	for _, batch := range []bool{false, true} {
		c.BatchOnly = batch
		c.InspectTools = batch
		if r, _, err := c.condense(t.Context(), q); err == nil || r != nil {
			t.Fatal("disabled", r, err)
		}
	}
}

func TestBriefNumberedRecords(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	for i := range 400 {
		fmt.Fprintf(&b, "INFO job=%04d value=%d\n", i, i*13)
		if i == 50 {
			b.WriteString("ERROR code=12 not found\n")
		}
	}
	for _, ext := range []string{"log", "jsonl", "ndjson", "csv", "tsv"} {
		path := "records." + ext
		putBriefFile(t, c, path, b.String())
		text, err := c.AgentBriefs(t.Context(), []string{"What was job-0231 in " + path + "?", "Find job 142 in " + path + "."}, "")
		if err != nil || !strings.Contains(text, "step +13") {
			t.Fatal(path, err, text)
		}
		for _, literal := range []string{"INFO job=0231 value=3003", "INFO job=0142 value=1846", "ERROR code=12 not found"} {
			if strings.Count(text, literal) != 1 {
				t.Fatal(literal, text)
			}
		}
	}
}

func TestPackPaged(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	for i := range 500 {
		fmt.Fprintf(&b, "record-%03d: data=%d\n", i, i*7)
		if i%50 == 0 {
			fmt.Fprintf(&b, "literal %d\n", i*i)
		}
	}
	body := b.String()
	putBriefFile(t, c, "values.txt", body)
	radius := 1
	q := CondenseInput{Op: "pack", Path: "values.txt", Since: "page", MaxLines: 7, MaxChars: 280, Match: "record-201", Context: &radius}
	var view strings.Builder
	var first string
	for i := range 100 {
		s := viewText(t, c, q)
		header, page, ok := strings.Cut(s, "\n")
		if !ok || header != "page end" && !strings.HasPrefix(header, "page:") {
			t.Fatal(s)
		}
		view.WriteString(page)
		if header == "page end" {
			break
		}
		if i == 0 {
			first = header
		}
		q.Since = header
	}
	decoded, err := analyze.UnpackText(view.String())
	if first == "" || err != nil || decoded != body || !strings.Contains(view.String(), "record-201: data=1407") {
		t.Fatal(view.String(), err)
	}
	q.Since = first
	putBriefFile(t, c, "values.txt", body+"changed")
	if r, _, err := c.condense(t.Context(), q); err == nil || r != nil {
		t.Fatal("accepted a stale result")
	}
	for _, raw := range []string{"page:1:fake\ntext", "page end\ntrailing"} {
		putBriefFile(t, c, "values.txt", raw)
		if got := viewText(t, c, CondenseInput{Op: "pack", Path: "values.txt", Since: "page"}); got != "page end\n"+raw {
			t.Fatal(got)
		}
	}
}

func TestPackMultiKeep(t *testing.T) {
	c := autoFixture(t)
	var raw strings.Builder
	for i := range 70 {
		fmt.Fprintf(&raw, "worker trace=%04x batch=%03d processing the archive for the history service\n", i*i+11, i)
	}
	putBriefFile(t, c, "jobs.log", raw.String())
	q := CondenseInput{Op: "pack", Path: "jobs.log", Args: []string{"batch=011", "batch=051"}}
	s := viewText(t, c, q)
	if !strings.HasPrefix(s, "[tokensaver pack v2 ") || !strings.Contains(s, "batch=011") || !strings.Contains(s, "batch=051") {
		t.Fatal(s)
	}
	if out, err := analyze.UnpackText(s); err != nil || out != raw.String() {
		t.Fatal(err)
	}
	q.Since = "page"
	q.MaxChars = 350
	first := viewText(t, c, q)
	q.Since, _, _ = strings.Cut(first, "\n")
	if !strings.HasPrefix(q.Since, "page:") {
		t.Fatal(first)
	}
	q.Args[0], q.Args[1] = q.Args[1], q.Args[0]
	if result, _, err := c.condense(t.Context(), q); err == nil || result != nil {
		t.Fatal("reused cursor after query change")
	}
	q.Since = ""
	q.Match = "batch"
	if result, _, err := c.condense(t.Context(), q); err == nil || result != nil {
		t.Fatal("accepted both args and match")
	}
}

func TestPackRespectsConfiguredPageLines(t *testing.T) {
	c := autoFixture(t)
	var b strings.Builder
	for i := range 96 {
		// Use irregular runs of six nodes. A simple modulo counter fits
		// both page budgets as one cycle and would skip the table test.
		group := i / 6
		fmt.Fprintf(&b, "deployment replica-%06d active on node-%02d\n", i, group*group%14*6+i%6)
	}
	src := b.String()
	putBriefFile(t, c, "nodes.txt", src)
	c.Limits.Chars = 8000
	for _, lines := range []int{40, 200} {
		c.Limits.Lines = lines
		text := viewText(t, c, CondenseInput{Op: "pack", Path: "nodes.txt", Since: "page"})
		if raw, err := analyze.UnpackText(text); err != nil || raw != src {
			t.Fatal(lines, err, text)
		}
		if strings.Contains(text, "[rows ") != (lines == 200) {
			t.Fatal(lines, text)
		}
	}
}

func TestPackTableHeaderDoesNotForcePaging(t *testing.T) {
	c := autoFixture(t)
	c.Limits.Chars, c.Limits.Lines = 8000, 60
	var b strings.Builder
	for i := range c.Limits.Lines {
		fmt.Fprintf(&b, "artifacts/export%05d.json\n", 501+i*i)
	}
	raw := b.String()
	putBriefFile(t, c, "artifacts.txt", raw)
	for _, since := range []string{"", "page"} {
		text := viewText(t, c, CondenseInput{Op: "pack", Path: "artifacts.txt", Since: since})
		if text != raw {
			t.Fatal("an unframed result fits in one call", text)
		}
	}
}
