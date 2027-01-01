package patch

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestLineBase(t *testing.T) {
	a, b, c := File{"a", "hit\n"}, File{"b", "other"}, File{"c", "context"}
	files, context := []File{a, b}, []File{c}
	matches := []string{"hit", "abc"}
	base := LineBase(files, context, matches)
	if !regexp.MustCompile("^[0-9a-f]{20}$").MatchString(base) || base != LineBase(files, context, matches) {
		t.Fatal(base)
	}
	for _, stale := range []string{
		Base(files, context), LineBase([]File{b, a}, context, matches),
		LineBase([]File{a, {"b", "changed"}}, context, matches),
		LineBase(files, []File{{"c", "changed"}}, matches),
		LineBase([]File{a}, []File{b, c}, matches),
		LineBase(files, context, []string{"abc", "hit"}),
		LineBase(files, context, []string{"hi", "tabc"}),
	} {
		raw := fmt.Appendf(nil, `["%s",[1,1,["changed"]]]`, stale)
		if got, err := LineDiff(files, context, matches, raw); err == nil || got != "" {
			t.Fatalf("accepted stale base %s", stale)
		}
	}
}

func TestLineMatches(t *testing.T) {
	for _, bad := range [][]string{
		nil, {""}, {" \t\u2003"}, {"x\ry"}, {"\n"}, {"x", "x"}, {"\xff"},
		{strings.Repeat("ä", 129)}, {"1", "2", "3", "4", "5", "6", "7", "8", "9"},
	} {
		if err := ValidateMatches(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	matches := []string{" literal ", "a.b", "Ω", "A", "B", "C", "D", strings.Repeat("ä", 128)}
	if err := ValidateMatches(matches); err != nil {
		t.Fatal(err)
	}
	if !MatchesLine("tab Ω!", matches) || !MatchesLine("a.b", matches) || !MatchesLine(" literal ", matches) ||
		MatchesLine("literal", matches) || MatchesLine("aXb", matches) || MatchesLine("ω", matches) {
		t.Fatal("expected exact case-sensitive substrings, retaining whitespace")
	}
}

func TestLineDiffRoundTrip(t *testing.T) {
	files := []File{
		{"one.txt", "hit\nhit\nhit\n" + strings.Repeat("safe\n", 9) + "Ω"},
		{"two.txt", "start\r\nhit\r\nΩ\r\n"},
	}
	context := []File{{"notes.md", "hit"}}
	matches := []string{"hit", "Ω"}
	raw := fmt.Appendf(nil, `["%s",[2,3,[]],[1,13,["last"]],[1,3,[]],[1,2,["new","extra"]],[2,2,["\tvalue"]]]`,
		LineBase(files, context, matches))
	diff, err := LineDiff(files, context, matches, raw)
	if err != nil {
		t.Fatal(err)
	}
	apply(t, files, diff, []string{
		"hit\nnew\nextra\n" + strings.Repeat("safe\n", 9) + "last",
		"start\r\n\tvalue\r\n",
	})
}

func TestLineDiffRejectsEntireProposal(t *testing.T) {
	files := []File{{"a", "hit\nhit\nHIT\n"}, {"b", "hit"}}
	matches := []string{"hit"}
	base := LineBase(files, nil, matches)
	for _, invalid := range [][]string{nil, {"hit", "hit"}, {"hit", "\r"}} {
		raw := fmt.Appendf(nil, `["%s",[1,1,["x"]]]`, LineBase(files, nil, invalid))
		if got, err := LineDiff(files, nil, invalid, raw); err == nil || got != "" {
			t.Fatalf("accepted invalid filters %q", invalid)
		}
	}
	for _, edit := range []string{
		`[0,1,["x"]]`, `[3,1,["x"]]`, `["a",1,["x"]]`, `[1,0,["x"]]`, `[1,-1,[]]`,
		`[1,4,["x"]]`, `[1,1.0,["x"]]`, `[1,null,["x"]]`, `[1,"1",["x"]]`, `[1,["hit"],["x"]]`,
		`[1,3,["x"]]`, `[1,1,["hit"]]`, `[1,1,["x"],true]`, `[1,1,["x"]],[1,1,[]]`,
		`[1,1,null]`, `[1,1,[null]]`, `[1,1,"x"]`, `[1,1,["x\n"]]`, `[1,1,["x\r"]]`,
		`[1,1,["\u0000"]]`, `[1,1,["\ud800"]]`, `[1,1,[]],[1,2,["hit","hit"]]`,
		`[1,1,["new"]],[2,1,[]]`, `[2,1,[""]]`, `[1,1,["x"]],[2,2,[]]`,
	} {
		raw := fmt.Appendf(nil, `["%s",%s]`, base, edit)
		if got, err := LineDiff(files, nil, matches, raw); err == nil || got != "" {
			t.Fatalf("accepted %s: %q", edit, got)
		}
	}
	for _, raw := range []string{`[]`, `["` + base + `"]`, `["` + base + `",[1,1,["x"]]] []`,
		`["` + base + `",[1,1,["` + "\xff" + `"]]]`,
		strings.Repeat(" ", MaxResponse) + `["` + base + `",[1,1,["x"]]]`} {
		if got, err := LineDiff(files, nil, matches, []byte(raw)); err == nil || got != "" {
			t.Fatalf("invalid envelope: %q, %v", got, err)
		}
	}
	for _, invalid := range []File{{"a", "hit"}, {"bad", ""}, {"bad", "a\r\nb\n"}, {"../bad", "hit"}} {
		targets := []File{files[0], invalid}
		raw := fmt.Appendf(nil, `["%s",[1,1,["x"]]]`, LineBase(targets, nil, matches))
		if got, err := LineDiff(targets, nil, matches, raw); err == nil || got != "" {
			t.Fatalf("accepted invalid target: %q", invalid)
		}
	}
}

func TestLineDiffEditLimit(t *testing.T) {
	files := []File{{"file", strings.Repeat("x\n", 65)}}
	matches := []string{"x"}
	raw := fmt.Appendf(nil, `["%s"`, LineBase(files, nil, matches))
	for n := 1; n <= 65; n++ {
		raw = fmt.Appendf(raw, `,[1,%d,["y"]]`, n)
		if n >= 64 {
			diff, err := LineDiff(files, nil, matches, append(raw, ']'))
			if (err == nil) != (n == 64) || (diff != "") != (n == 64) {
				t.Fatalf("%d edits: %q, %v", n, diff, err)
			}
		}
	}
}
