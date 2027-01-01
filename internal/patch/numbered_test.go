package patch

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestNumberedBase(t *testing.T) {
	a, b := File{"a", "first\n"}, File{"b", "second\r\n"}
	c, d := File{"c", "notes"}, File{"d", "more"}
	files, context := []File{a, b}, []File{c, d}
	base := NumberedBase(files, context)
	if !regexp.MustCompile(`^[0-9a-f]{20}$`).MatchString(base) || base != NumberedBase(files, context) {
		t.Fatalf("invalid or unstable base %q", base)
	}
	for _, stale := range []string{
		Base(files, context), LineBase(files, context, nil), LineBase(files, context, []string{"first"}),
		NumberedBase([]File{b, a}, context), NumberedBase(files, []File{d, c}),
		NumberedBase([]File{a, {"b", "second\n"}}, context),
		NumberedBase([]File{a, {"other", b.Text}}, context),
		NumberedBase(files, []File{c, {"d", "changed"}}),
		NumberedBase([]File{a}, []File{b, c, d}),
	} {
		raw := fmt.Appendf(nil, `["%s",[1,1,1,["edited"]]]`, stale)
		if got, err := NumberedDiff(files, context, raw); err == nil || got != "" {
			t.Fatalf("accepted stale or incompatible base %q", stale)
		}
	}
}

func TestNumberedDiffRoundTrip(t *testing.T) {
	middle := strings.Repeat("unchanged\n", 10)
	files := []File{
		{"src/main.go", "same\nsame\nsame\n\n" + middle + "same\nsame"},
		{"config.ini", "first\r\nsecond\r\nthird\r\nlast\r\n"},
		{"other.txt", "no change"},
	}
	context := []File{{"notes.md", "instructions"}}
	// Deliberately reverse the edit order. The last hunk still addresses
	// original lines 15–16 after the earlier replacement grows.
	raw := fmt.Appendf(nil, `["%s",[1,15,16,["Ω"]],[2,2,3,[]],[1,4,4,["\tline"]],[1,2,3,["a","b","c"]],[2,4,4,["z","end"]]]`, NumberedBase(files, context))
	diff, err := NumberedDiff(files, context, raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(diff, "@@ -") != 3 || strings.Count(diff, "No newline") != 2 || strings.Contains(diff, "other.txt") {
		t.Fatal(diff)
	}
	apply(t, files, diff, []string{
		"same\na\nb\nc\n\tline\n" + middle + "Ω",
		"first\r\nz\r\nend\r\n", files[2].Text,
	})
}

func TestNumberedDiffEndings(t *testing.T) {
	for _, tc := range []struct{ original, edit, want string }{
		{"a\r\nb\r\nc", `[1,2,3,["x","y"]]`, "a\r\nx\r\ny"},
		{"a\nb\nc", `[1,2,3,[]]`, "a\n"},
		{"a\n", `[1,1,1,[""]]`, "\n"},
		{"x", `[1,1,1,["first","","last"]]`, "first\n\nlast"},
		{"a\r\nb\r\n", `[1,1,2,["\ud83d\ude00","\ufffd"]]`, "😀\r\n�\r\n"},
	} {
		files := []File{{"sample.txt", tc.original}}
		body := fmt.Appendf(nil, `["%s",%s]`, NumberedBase(files, nil), tc.edit)
		got, err := NumberedDiff(files, nil, body)
		if err != nil {
			t.Fatal(err)
		}
		apply(t, files, got, []string{tc.want})
	}
}

func TestNumberedDiffRejectsEntireProposal(t *testing.T) {
	files := []File{{"a", "A\nB\nC\nD\n"}, {"b", "one\ntwo"}}
	base := NumberedBase(files, nil)
	reject := func(raw []byte) {
		t.Helper()
		if got, err := NumberedDiff(files, nil, raw); err == nil || got != "" {
			t.Fatalf("accepted %.120q: %q, %v", raw, got, err)
		}
	}
	for _, edits := range []string{
		`[0,1,1,["x"]]`, `[3,1,1,["x"]]`, `["a",1,1,["x"]]`, `[1,0,1,["x"]]`,
		`[1,-1,1,[]]`, `[1,1,0,[]]`, `[1,3,2,["x"]]`, `[1,1,5,[]]`, `[1,5,5,[]]`,
		`[1,1.5,2,[]]`, `[1,1,1.0,[]]`, `[1,1,1e0,[]]`, `[1,1,null,[]]`, `[1,null,1,[]]`,
		`[1,1,"1",[]]`, `[1,1,999999999999999999999999,[]]`, `[1,1,["x"]]`, `[1,1,1,[],0]`,
		`[1,1,1,null]`, `[1,1,1,"x"]`, `[1,1,1,[null]]`, `[1,1,1,[1]]`, `[1,1,1,["a\nb"]]`,
		`[1,1,1,["\r"]]`, `[1,1,1,["\u0000"]]`, `[1,1,1,["\udfff"]]`, `[1,1,1,["` + "\xff" + `"]]`,
		`[1,2,3,["B","C"]]`, `[1,1,4,[]]`, `[1,1,1,[]],[1,2,4,[]]`, `[2,1,2,[""]]`,
		`[1,2,3,["x"]],[1,1,2,["y"]]`, `[1,1,4,["x"]],[1,2,2,["y"]]`,
		`[1,2,2,["x"]],[1,2,2,["y"]]`, `[1,1,2,[]],[1,3,4,["A","B","C","D"]]`,
		`[1,1,1,["x"]],[2,1,2,[]]`, `[1,1,1,["x"]],[2,1,3,["y"]]`,
		`[1,1,1,["x"]],[2,1,1,["one","two"]],[2,2,2,[]]`,
	} {
		reject(fmt.Appendf(nil, `["%s",%s]`, base, edits))
	}
	for _, raw := range []string{"[]", `["` + base + `"]`, `["` + base + `",[1,1,1,["x"]]] []`,
		strings.Repeat(" ", MaxResponse) + `["` + base + `",[1,1,1,["x"]]]`} {
		reject([]byte(raw))
	}
	for _, invalid := range []File{{"a", "duplicate"}, {"../secret", "a"}, {"b", ""}, {"b", "a\r\nb\n"}, {"b", "\x00"}} {
		targets := []File{files[0], invalid}
		raw := fmt.Appendf(nil, `["%s",[1,1,1,["x"]]]`, NumberedBase(targets, nil))
		if got, err := NumberedDiff(targets, nil, raw); err == nil || got != "" {
			t.Fatalf("accepted invalid target %q", invalid)
		}
	}
}

func TestNumberedDiffEditLimit(t *testing.T) {
	files := []File{{"target", strings.Repeat("orig\n", 65)}}
	raw := fmt.Appendf(nil, `["%s"`, NumberedBase(files, nil))
	for i := 1; i <= 65; i++ {
		raw = fmt.Appendf(raw, `,[1,%d,%d,["x"]]`, i, i)
		if i >= 64 {
			got, err := NumberedDiff(files, nil, append(raw, ']'))
			if i == 64 && (err != nil || strings.Count(got, "+x\n") != 64) || i == 65 && (err == nil || got != "") {
				t.Fatalf("%d edits: %v %q", i, err, got)
			}
		}
	}
}
