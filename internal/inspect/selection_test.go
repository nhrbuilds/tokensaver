package inspect

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestSelectionUnion(t *testing.T) {
	data := []byte("é\r\na.b\r\nthree\r\nfour\r\naxb\r\nskip\r\nlast")
	q := Selection{Matches: []string{"a.b", "none", "last", "None"}, Context: 1, Ranges: []LineSpan{{2, 4}, {1, 1}}}
	spans, missing, err := q.Select(t.Context(), "x.md", data, 6)
	if err != nil || !slices.Equal(missing, []int{2, 4}) || len(spans) != 2 {
		t.Fatal(spans, missing, err)
	}
	if string(data[spans[0].Start:spans[0].End]) != "é\r\na.b\r\nthree\r\nfour\r\n" || string(data[spans[1].Start:spans[1].End]) != "skip\r\nlast" {
		t.Fatal(spans)
	}
	if result, _, err := q.Select(t.Context(), "x.md", data, 5); result != nil || !errors.Is(err, ErrBudget) {
		t.Fatal(result, err)
	}
	q = Selection{Matches: []string{"none"}}
	if result, miss, err := q.Select(t.Context(), "x.md", nil, 1); result != nil || !slices.Equal(miss, []int{1}) || err != nil {
		t.Fatal(result, miss, err)
	}
}

func TestSelectionScopeAndRange(t *testing.T) {
	for _, test := range []struct {
		path, body string
		end        int
	}{
		{"code.py", "import os\n\n\ndef run():\n    return 'needle'\n\ndef skip(): pass", 5},
		{"code.go", "package main\n\n\nfunc run(){\n println(\"needle\")\n}\nfunc skip(){}", 6},
		{"code.ts", "export const x=1;\n\n\nfunction run(){\n return 'needle';\n}\nfunction skip(){}", 6},
	} {
		q := Selection{Scope: true, Matches: []string{"needle"}, Ranges: []LineSpan{{1, 1}}}
		got, _, err := q.Select(t.Context(), test.path, []byte(test.body), 10)
		if err != nil || len(got) != 2 || got[0].First != 1 || got[0].Last != 1 || got[1].First != 4 || got[1].Last != test.end {
			t.Errorf("%s: %v %v", test.path, got, err)
		}
	}
}

func TestSelectionInvalid(t *testing.T) {
	for _, q := range []Selection{
		{}, {Ranges: []LineSpan{{1, 2}}}, {Ranges: []LineSpan{{0, 1}}}, {Ranges: []LineSpan{{2, 1}}},
		{Matches: []string{"a", "a"}}, {Matches: []string{"a\nb"}}, {Matches: []string{"a"}, Scope: true, Context: 1}, {Matches: []string{"a"}, Context: 21},
		{Matches: []string{"a"}, Scope: true},
	} {
		if r, _, err := q.Select(t.Context(), "f.txt", []byte("a\n"), 2); r != nil || err == nil {
			t.Fatal(q, r)
		}
	}
	q := Selection{Matches: []string{"a"}}
	for _, data := range []string{"\xff", "a\x00", strings.Repeat("a", 2<<20+1)} {
		if _, _, err := q.Select(t.Context(), "f.txt", []byte(data), 2); err == nil {
			t.Fatal("invalid input")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := q.Select(ctx, "f", nil, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestExcludeWholeLines(t *testing.T) {
	const data = "OK 1\r\nOK 20\r\nOK 3\r\nOK 4\r\nOK 5\r\nnot OK 1\nOK 1 but not really\nOK 7\nWARN OK 8\nOK 9\n"
	q := Selection{Exclude: "(WARN )?OK [0-9]+", Matches: []string{"OK 20"}, Context: 1, Ranges: []LineSpan{{5, 5}}}
	for _, tail := range []string{"", "\n"} {
		d := []byte(strings.TrimSuffix(data, "\n") + tail)
		got, miss, err := q.Select(t.Context(), "log", d, 7)
		if err != nil || len(miss) > 0 || len(got) != 3 || got[0].First != 1 || got[0].Last != 3 || got[1].First != 5 || got[1].Last != 7 || got[2].First != 9 || got[2].Last != 9 || string(d[:got[0].End]) != "OK 1\r\nOK 20\r\nOK 3\r\n" {
			t.Fatal(err, got, miss)
		}
		if r, _, err := q.Select(t.Context(), "log", d, 6); !errors.Is(err, ErrBudget) || r != nil {
			t.Fatal(err, r)
		}
	}
	for _, s := range []string{"", "OK 1\n", "OK 12", "OK 2\r\n"} {
		if got, _, err := (Selection{Exclude: "OK [0-9]+"}).Select(t.Context(), "log", []byte(s), 1); err != nil || len(got) != 0 {
			t.Fatal(s, err, got)
		}
	}
	for _, q := range []Selection{{Exclude: ".*"}, {Exclude: "foo)|bar("}, {Exclude: "("}, {Exclude: "(foo){999}"}, {Exclude: "a\nb"}, {Exclude: "x", Matches: []string{"unknown"}}, {Exclude: "OK", Scope: true}} {
		if r, _, err := q.Select(t.Context(), "log", []byte(data), 100); err == nil || r != nil {
			t.Error("invalid", q)
		}
	}
}

func TestExcludeDiagnostics(t *testing.T) {
	input := "ok\nwarning: item\nERR why\nCrashLoopBackOff\nretry now\nTraceback\n\nneutral"
	got, _, err := (Selection{Exclude: ".+"}).Select(t.Context(), "out", []byte(input), 20)
	if err != nil || len(got) != 1 || got[0].First != 2 || got[0].Last != 7 {
		t.Fatal(err, got)
	}
}

func FuzzExcludeLines(f *testing.F) {
	f.Add("ok 1\nok 2\nok 3\nextra\nok 4\n", "ok [0-9]+")
	f.Add("x\r\nx\rx\n", "x")
	f.Add("ok\nwarnings\nbad\n", "(ok|bad)")
	f.Fuzz(func(t *testing.T, raw, expr string) {
		if len(raw) > 4096 || len(expr) > 64 || expr == "" {
			return
		}
		d := []byte(raw)
		got, _, err := (Selection{Exclude: expr}).Select(t.Context(), "a.log", d, 5000)
		if err != nil {
			return
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			t.Fatal(err)
		}
		re.Longest()
		pos := 0
		for i, line := range strings.SplitAfter(raw, "\n") {
			if line == "" {
				continue
			}
			value := line
			if strings.HasSuffix(line, "\n") {
				value = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			}
			loc := re.FindStringIndex(value)
			if loc == nil || loc[0] != 0 || loc[1] != len(value) {
				if !slices.ContainsFunc(got, func(r SourceRange) bool {
					return r.First <= i+1 && r.Last >= i+1 && r.Start <= pos && r.End >= pos+len(line)
				}) {
					t.Fatal("lost nonmatching record", i)
				}
			}
			pos += len(line)
		}
	})
}

func TestDuplicateSelection(t *testing.T) {
	const data = "A\r\nx\n \nA \na\nA\n\n \nWARNING: retry\nFAIL\nblank\nA"
	s := Selection{Duplicates: true}
	got, missing, err := s.Select(t.Context(), "x", []byte(data), 5)
	if err != nil || len(missing) > 0 || len(got) != 4 {
		t.Fatal(got, missing, err)
	}
	for i, expected := range []string{"A\r\n", "A\n", "WARNING: retry\nFAIL\n", "A"} {
		if text := data[got[i].Start:got[i].End]; text != expected {
			t.Fatalf("unexpected %q", text)
		}
	}
	if r, _, err := s.Select(t.Context(), "x", []byte(data), 4); !errors.Is(err, ErrBudget) || r != nil {
		t.Fatal(r, err)
	}
	s.Context = 1
	const overlap = "repeat\nsame\nrepeat\nsame\nskip\nskip2\nrepeat"
	got, _, err = s.Select(t.Context(), "x", []byte(overlap), 7)
	if err != nil || len(got) != 1 || got[0].Start != 0 || got[0].End != len(overlap) {
		t.Fatal(got, err)
	}
	for _, bad := range []Selection{{Scope: true}, {Exclude: "x"}, {Matches: []string{"x"}}, {Ranges: []LineSpan{{1, 1}}}, {Context: 21}, {Context: -1}} {
		bad.Duplicates = true
		if _, _, err := bad.Select(t.Context(), "path", []byte(data), 20); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestDuplicateSelectionDistinctLimit(t *testing.T) {
	var raw strings.Builder
	for i := range 100001 {
		raw.WriteString(strconv.Itoa(i) + "\n")
	}
	s := Selection{Duplicates: true}
	if ranges, _, err := s.Select(t.Context(), "x", []byte(raw.String()), 2); err == nil || ranges != nil || !strings.Contains(err.Error(), "distinct") {
		t.Fatal(ranges, err)
	}
}
