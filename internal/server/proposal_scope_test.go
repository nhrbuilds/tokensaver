package server

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/patch"
)

func TestScopedProposal(t *testing.T) {
	c := autoFixture(t)
	for _, structured := range []bool{true, false} {
		p := Proposal{Structured: structured, Targets: []patch.File{
			{Path: "a.py", Text: "import math\ndef one():\n    return 1\ndef two():\n    return 2\ndef skip():\n    return 3\n"},
			{Path: "b.js", Text: "const base = 1;\r\nexports.three = () => base;\r\n"},
		}, Context: []patch.File{{Path: "notes.txt", Text: "Check totals\n"}}}
		names := []string{"one", "two", "three"}
		if err := p.LimitFunctions(t.Context(), names); err != nil {
			t.Fatal(err)
		}
		base := p.rangeBase()
		prompt, err := c.ProposalPrompt(t.Context(), p, "Adjust totals", nil, nil)
		if err != nil || strings.Contains(prompt, "skip") || strings.Contains(prompt, "return 3") {
			t.Fatal(err, prompt)
		}
		for _, want := range []string{base, "import math", "const base = 1;", "Lines 2-3", "3|    return 1", "Lines 4-5", "2|exports.three", "Check totals"} {
			if !strings.Contains(prompt, want) {
				t.Fatal(want, prompt)
			}
		}
		reply := func(first, last int) []byte {
			if structured {
				return []byte(fmt.Sprintf(`{"base":"%s","edits":[{"target":2,"first":2,"last":2,"new":["exports.three = () => 3;"]},{"target":1,"first":%d,"last":%d,"new":["    return 4"]}]}`, base, first, last))
			}
			return []byte(fmt.Sprintf(`["%s",[2,2,2,["exports.three = () => 3;"]],[1,%d,%d,["    return 4"]]]`, base, first, last))
		}
		valid := reply(3, 3)
		if diff, err := p.Diff(valid); err != nil || !strings.Contains(diff, "+    return 4\n") || !strings.Contains(diff, "+exports.three = () => 3;\r\n") {
			t.Fatal(err, diff)
		}
		for _, span := range [][2]int{{1, 1}, {3, 4}, {5, 6}, {7, 7}, {2, 5}} {
			if diff, err := p.Diff(reply(span[0], span[1])); err == nil || diff != "" {
				t.Fatal(span, err, diff)
			}
		}
		p.Context[0].Text += "More\n"
		if diff, err := p.Diff(valid); err == nil || diff != "" {
			t.Fatal("accepted changed context")
		}
		p.Context[0].Text = "Check totals\n"
		p.Targets[0].Text += "x = 1\n"
		if diff, err := p.Diff(valid); err == nil || diff != "" {
			t.Fatal("accepted changed hidden lines")
		}
		p.Targets[0].Text = strings.TrimSuffix(p.Targets[0].Text, "x = 1\n")
		p.scope = nil
		if diff, err := p.Diff(valid); err == nil || diff != "" {
			t.Fatal("accepted scoped reply as unscoped")
		}
		p.Numbered = false
		if err := p.LimitFunctions(t.Context(), []string{"three", "two", "one"}); err != nil {
			t.Fatal(err)
		}
		if diff, err := p.Diff(valid); err == nil || diff != "" {
			t.Fatal("accepted changed selector order")
		}
	}
}

func TestScopedNoFallback(t *testing.T) {
	p := Proposal{Targets: []patch.File{{Path: "a.py", Text: "def one(): pass\n"}, {Path: "b.py", Text: "def two(): pass\n"}}}
	for _, names := range [][]string{nil, {"one"}, {"one", "two", "absent"}, {"one", "two", "one"}, {"one", "two", "bad!"}, {"one", "two", "a", "b", "c", "d", "e", "f", "g"}} {
		if err := p.LimitFunctions(t.Context(), names); err == nil || p.Numbered || p.scope != nil {
			t.Fatal(names, err)
		}
	}
	if err := p.LimitFunctions(t.Context(), []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	c := autoFixture(t)
	c.Limits.Lines = 3
	if prompt, err := c.ProposalPrompt(t.Context(), p, "Revise", nil, nil); err == nil || prompt != "" {
		t.Fatal("partial prompt", prompt)
	}
}
