package patch

import (
	"fmt"
	"strings"
	"testing"
)

func TestUniformReplacement(t *testing.T) {
	f := []File{{"a.ini", "x=y\r\n# y x longer_x βx x字 x\u0301 x₂\r\nx"}, {"b.txt", "y\n"}}
	p, err := PlanReplacements(f, nil, []string{"x", "y"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if p.Summary() != "a.ini [3 2]\nb.txt [0 1]\n" {
		t.Fatal(p.Summary())
	}
	diff, err := p.Diff([]string{"y", "λ"})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"+y=λ\r\n", "+# λ y longer_x βx x字 x\u0301 x₂\r\n", "+y\n\\ No newline at end of file\n", "-y\n+λ\n"} {
		if !strings.Contains(diff, part) {
			t.Fatalf("missing %q in %q", part, diff)
		}
	}
	reply := fmt.Sprintf(`["%s",["x","y"],["y","λ"]]`, p.Base())
	if got, err := p.Proposal([]byte(reply)); err != nil || got != diff {
		t.Fatal(err, got)
	}
	for _, bad := range []string{`[]`, `["x","z"]`, `["x","z"],["y","a"],["y","b"]`, `["y","z"],["x","a"]`, `["x","x"],["y","z"]`, `["x","z"],["y",null]`, `["x","\ud800"],["y","a"]`, `["x","\n"],["y","a"]`} {
		if got, err := p.Proposal(fmt.Appendf(nil, `["%s",%s]`, p.Base(), bad)); err == nil || got != "" {
			t.Fatal(bad)
		}
	}
	for _, other := range []*ReplacementPlan{
		mustPlan(t, f, nil, []string{"x", "y"}, false),
		mustPlan(t, f, nil, []string{"y", "x"}, true),
		mustPlan(t, []File{f[1], f[0]}, nil, []string{"x", "y"}, true),
		mustPlan(t, f, []File{{"spec", "v2"}}, []string{"x", "y"}, true),
	} {
		if got, err := other.Proposal([]byte(reply)); err == nil || got != "" {
			t.Fatal("replayed with different scope")
		}
	}
}

func mustPlan(t *testing.T, files, context []File, matches []string, word bool) *ReplacementPlan {
	t.Helper()
	p, err := PlanReplacements(files, context, matches, word)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestUniformLimits(t *testing.T) {
	for _, tc := range []struct {
		text    string
		matches []string
	}{
		{"xxx", []string{"xx"}}, {"abc", []string{"ab", "bc"}}, {"abc", []string{"abc", "ab"}},
		{"abc", []string{"abc", "x"}}, {"x\r\nx\n", []string{"x"}}, {"x", []string{"x", "x"}},
		{strings.Repeat("x", 65537), []string{"x"}},
	} {
		if _, err := PlanReplacements([]File{{"a", tc.text}}, nil, tc.matches, false); err == nil {
			t.Fatal(tc.matches)
		}
	}
	p := mustPlan(t, []File{{"a", strings.Repeat("x\n", 5000)}}, nil, []string{"x"}, false)
	for _, values := range [][]string{nil, {"x"}, {" "}, {"a\nb"}, {"x", "y"}, {strings.Repeat("y", 1024)}, {strings.Repeat("y", 1025)}} {
		if got, err := p.Diff(values); err == nil || got != "" {
			t.Fatal("accepted invalid value")
		}
	}
	if got, err := p.Diff([]string{"z"}); err != nil || strings.Count(got, "+z\n") != 5000 {
		t.Fatal(err)
	}
}
