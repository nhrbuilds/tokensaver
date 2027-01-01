package inspect

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestManifestRanges(t *testing.T) {
	const builds = "[[build]]\nname='old'\n[build.options]\njobs=1\n[[build]]\nname='new'\n[build.options]\njobs=0x42 # exact"
	for _, tc := range []struct {
		file, data, path, want string
	}{
		{"ci.yaml", "run:\n  - env: prod\n    retry: false\n  - env: test\n", "/run/0/retry", "2:    retry: false\n"},
		{"a.yml", "-\n  n: a\n- # note\n  n: b\n", "/0", "0:-\n  n: a\n"},
		{"a.yml", "-\n  n: a\n- # note\n  n: b\n", "/1", "2:- # note\n  n: b\n"},
		{"a.yml", "x:\r\n  url: |-\r\n    http://a\r\n    b\r\ny: end", "/x/url", "1:  url: |-\r\n    http://a\r\n    b\r\n"},
		{"a.yml", "x: {a/b: [1, 2], b: false}\ny: 3", "/x/a~1b/1", "0:x: {a/b: [1, 2], b: false}\n"},
		{"a.yml", "'0':\n  '~': 'snow'\n", "/0/~0", "1:  '~': 'snow'\n"},
		{"a.yml", "empty:\nnext: 1", "/empty", "0:empty:\n"},
		{"a.TOML", builds, "/build/1/options/jobs", "4:[[build]]\n6:[build.options]\njobs=0x42 # exact"},
		{"a.toml", "[section]\r\nx=1\r\n'a.b' = '''\r\nline1\r\nline2'''\r\nz=4", "/section/a.b", "0:[section]\r\n2:'a.b' = '''\r\nline1\r\nline2'''\r\n"},
		{"a.toml", "a.b.c=[\n  {x=1},\n  {x=2},\n]\na.other = 2", "/a/b/c/1/x", "0:a.b.c=[\n  {x=1},\n  {x=2},\n]\n"},
		{"a.toml", "x=1\n[t.a]\nx=2\n[u]\ny=3\n[t.b]\nx=4", "/t", "1:[t.a]\nx=2\n5:[t.b]\nx=4"},
		{"a.toml", "[[a]]\n[[a.b]]\nc=1\n[[a]]\n[[a.b]]\nc=2\n[[a.b]]\nc=3", "/a/1/b/1/c", "3:[[a]]\n6:[[a.b]]\nc=3"},
	} {
		t.Run(tc.file+tc.path, func(t *testing.T) {
			spans, err := ManifestRanges(t.Context(), tc.file, []byte(tc.data), []string{tc.path})
			if err != nil {
				t.Fatal(err)
			}
			var text strings.Builder
			for _, r := range spans[0] {
				if strings.Count(tc.data[:r.Start], "\n")+1 != r.First || strings.Count(strings.TrimSuffix(tc.data[:r.End], "\n"), "\n")+1 != r.Last {
					t.Fatal(r)
				}
				fmt.Fprintf(&text, "%d:%s", r.First-1, tc.data[r.Start:r.End])
			}
			if text.String() != tc.want {
				t.Fatalf("got %q want %q", text.String(), tc.want)
			}
		})
	}
}

func TestManifestRefusesAmbiguity(t *testing.T) {
	for _, test := range []struct{ file, data, path string }{
		{"a.yml", "x: 1\nx: 2", "/x"}, {"a.yml", "x: 1\n---\nx: 2", "/x"},
		{"a.yml", "x: [1]", "/x/01"}, {"a.yml", "x: [1]", "/x/-1"}, {"a.yml", "x: [1]", "/x/1"},
		{"a.yml", "x: 2\n1: a", "/x"}, {"a.yml", "x: &a true\ny: *a", "/y"},
		{"a.yml", "x: !!str 1", "/x"}, {"a.yml", "x: 1\ny: [", "/x"}, {"a.yml", "x: 1\ry: 2", "/x"},
		{"a.yml", "x: 1", "/x~9"}, {"a.yml", "x: 1", "x"}, {"a.yml", "x: 1", "/x/a"},
		{"a.toml", "n=1\nn=2", "/n"}, {"a.toml", "n={v=[1]}", "/n/v/00"}, {"a.toml", "n=1\n[", "/n"},
		{"a.toml", "n={v=1}", "/n/u"}, {"a.toml", "[n]\nx=1", "/n/missing"},
		{"a.toml", "n=1\x00", "/n"}, {"a.toml", "n=1 #" + strings.Repeat(" ", 512<<10), "/n"},
		{"a.txt", "n=1", "/n"},
	} {
		if got, err := ManifestRanges(t.Context(), test.file, []byte(test.data), []string{test.path}); err == nil || got != nil {
			t.Errorf("accepted %s %q", test.file, test.path)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ManifestRanges(ctx, "a.yml", []byte("x: 1"), []string{"/x"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func FuzzManifestSource(f *testing.F) {
	f.Add("x: [a,b]\n", "/x/1")
	f.Add("[x]\ny='test'", "/x/y")
	f.Fuzz(func(t *testing.T, data, path string) {
		for _, name := range []string{"a.yml", "a.toml"} {
			rows, err := ManifestRanges(t.Context(), name, []byte(data), []string{path})
			if err != nil {
				continue
			}
			if len(rows) != 1 || len(rows[0]) == 0 {
				t.Fatal("empty result")
			}
			end := 0
			for _, span := range rows[0] {
				if span.Start < end || span.End > len(data) || span.Start >= span.End || span.First < 1 || span.Last < span.First {
					t.Fatal(span)
				}
				end = span.End
			}
		}
	})
}
