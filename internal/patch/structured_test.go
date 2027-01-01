package patch

import (
	"fmt"
	"strings"
	"testing"
)

func TestStructuredEquivalent(t *testing.T) {
	targets := []File{{"main.py", "n = 1\r\n"}}
	context := []File{{"spec.txt", "require two"}}
	base := Base(targets, context, "test.py")
	initial := fmt.Appendf(nil, `["%s",[1,["n = 1"],["n = 2"]],[2,[],["assert n == 2","print('✓')"]]]`, base)
	want, err := Diff(targets, context, initial, "test.py")
	if err != nil {
		t.Fatal(err)
	}
	proposal := fmt.Appendf(nil, `{"edits":[{"old":["n = 1"],"new":["n = 2"],"target":1},{"target":2,"old":[],"new":["assert n == 2","print('✓')"]}],"base":"%s"}`, base)
	got, err := StructuredDiff(targets, context, proposal, "test.py")
	if err != nil || want != got {
		t.Fatal(got, err)
	}
	context[0].Text = "require three"
	if got, err := StructuredDiff(targets, context, proposal, "test.py"); err == nil || got != "" {
		t.Fatal("accepted stale context")
	}
}

func TestStructuredRejectsAmbiguousOrInvalidReplies(t *testing.T) {
	targets := []File{{"main.go", "a\nb\n"}}
	base := Base(targets, nil)
	edit := `{"target":1,"old":["a"],"new":["A"]}`
	valid := fmt.Sprintf(`{"base":"%s","edits":[%s]}`, base, edit)
	if got, err := StructuredDiff(targets, nil, []byte(valid)); err != nil || !strings.Contains(got, "-a\n+A\n") {
		t.Fatal(got, err)
	}
	bad := []string{valid + valid, valid + strings.Repeat(" ", MaxResponse), "[]", "null", "{}", valid[:len(valid)-1],
		strings.Replace(valid, "base", "Base", 1), strings.Replace(valid, `"base"`, `"b\u0061se":"x","base"`, 1),
		strings.Replace(valid, base, "unknown", 1), strings.Replace(valid, edit, "", 1), strings.Replace(valid, "["+edit+"]", "null", 1),
		strings.Replace(valid, edit, strings.Repeat(edit+",", 64)+edit, 1)}
	for _, item := range []string{
		"null", `[]`, `{"target":1,"old":["a"]}`, `{"target":1,"old":["a"],"new":["x"],"path":"other"}`,
		`{"target":2,"target":1,"old":["a"],"new":["A"]}`,
		`{"target":1,"old":["a"],"new":["x"],"n\u0065w":["A"]}`,
		`{"target":1,"old":["a"],"new":["\ud800"]}`, `{"target":1,"old":["a"],"new":["A\nB"]}`,
		`{"target":1,"old":["a"],"new":null}`, `{"target":1.0,"old":["a"],"new":["A"]}`,
		`{"target":2,"old":[],"new":["x"]}`, edit + "," + edit, strings.Replace(edit, "A", string([]byte{0xff}), 1),
	} {
		bad = append(bad, strings.Replace(valid, edit, item, 1))
	}
	for i, raw := range bad {
		if out, err := StructuredDiff(targets, nil, []byte(raw)); err == nil || out != "" {
			t.Fatalf("accepted case %d: %q", i, out)
		}
	}
}

func TestStructuredCoordinates(t *testing.T) {
	files := []File{{"one.go", "header\r\n\titem := 1\r\n\titem := 1\r\n"}}
	refs := []File{{"guide.md", "retain first"}}
	matches := []string{"item"}
	rel := RelativeBase(files, refs, matches)
	num := NumberedBase(files, refs)
	line := fmt.Sprintf(`{"base":"%s","edits":[{"target":1,"line":3,"relative":["if ok {","\tupdate()","","}"]}]}`, rel)
	numbered := fmt.Sprintf(`{"base":"%s","edits":[{"target":1,"first":3,"last":3,"new":["\tif ok {","\t\tupdate()","","\t}"]}]}`, num)
	want, err := LineDiff(files, refs, matches, fmt.Appendf(nil, `["%s",[1,3,["\tif ok {","\t\tupdate()","","\t}"]]]`, LineBase(files, refs, matches)))
	if err != nil || !strings.Contains(want, "+\tif ok {\r\n+\t\tupdate()\r\n+\r\n+\t}\r\n") {
		t.Fatal(want, err)
	}
	if got, err := StructuredLineDiff(files, refs, matches, []byte(line)); err != nil || got != want {
		t.Fatal(err, got)
	}
	if got, err := StructuredNumberedDiff(files, refs, []byte(numbered)); err != nil || got != want {
		t.Fatal(err, got)
	}
	for _, bad := range []string{
		numbered, strings.Replace(line, rel, LineBase(files, refs, matches), 1),
		strings.Replace(line, "relative", "new", 1), strings.Replace(line, "if ok", "  if ok", 1),
		strings.Replace(line, `"line":3`, `"line":1`, 1), strings.Replace(line, `"line":3`, `"line":3,"line":2`, 1),
		strings.Replace(line, `"line":3`, `"line":4`, 1), strings.Replace(line, `"line":3`, `"line":3.0`, 1),
		strings.Replace(line, "update()", `\ud800`, 1),
	} {
		if got, err := StructuredLineDiff(files, refs, matches, []byte(bad)); err == nil || got != "" {
			t.Fatal(bad, got)
		}
	}
	for _, bad := range []string{
		line, strings.Replace(numbered, num, rel, 1), strings.Replace(numbered, `"last":3`, `"last":2`, 1),
		strings.Replace(numbered, `"first":3`, `"first":3,"first":1`, 1), strings.Replace(numbered, `"last":3`, `"last":4`, 1),
	} {
		if got, err := StructuredNumberedDiff(files, refs, []byte(bad)); err == nil || got != "" {
			t.Fatal(bad, got)
		}
	}
	refs[0].Text = "changed"
	if got, err := StructuredLineDiff(files, refs, matches, []byte(line)); err == nil || got != "" {
		t.Fatal(got)
	}
}

func TestStructuredIndentationLimit(t *testing.T) {
	files := []File{{"one.py", strings.Repeat(" ", MaxResponse/2) + "value\n"}}
	matches := []string{"value"}
	reply := fmt.Appendf(nil, `{"base":"%s","edits":[{"target":1,"line":1,"relative":["new","next"]}]}`, RelativeBase(files, nil, matches))
	if got, err := StructuredLineDiff(files, nil, matches, reply); err == nil || got != "" || !strings.Contains(err.Error(), "256 KiB") {
		t.Fatal(err)
	}
}
