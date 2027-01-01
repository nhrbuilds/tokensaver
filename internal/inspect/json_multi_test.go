package inspect

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"tokensaver/internal/condense"
)

func TestJSONCombinedExact(t *testing.T) {
	const source = " \n" + `[null , {"skip": 1, "skip": 2, "a/b" : [1.00E+900,   {"~" : "\ud83c\udf0d"} ], "":true} , "বাংলা"]`
	pointers := []string{"/2", "/1/a~1b/1/~0", "/1/a~1b/0", "/1/a~1b/1", "/0", "/1/"}
	const want = `["বাংলা","\ud83c\udf0d",1.00E+900,{"~" : "\ud83c\udf0d"},null,true]`
	limit := condense.Limits{Lines: 1, Chars: utf8.RuneCountInString(want)}
	if got, err := SelectJSON(t.Context(), []byte(source), pointers, limit); got != want || err != nil {
		t.Fatalf("got %q, %v", got, err)
	}
	limit.Chars--
	if got, err := SelectJSON(t.Context(), []byte(source), pointers, limit); got != "" || !errors.Is(err, ErrBudget) {
		t.Fatalf("over budget %q, %v", got, err)
	}
	multiline := []byte("{\"a\":[1,\n2],\"b\":[3,\n4]}")
	if got, err := SelectJSON(t.Context(), multiline, []string{"/a", "/b"}, condense.Limits{Lines: 2, Chars: 100}); got != "" || !errors.Is(err, ErrBudget) {
		t.Fatalf("combined lines %q, %v", got, err)
	}
}

func TestJSONCombinedAtomic(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		pointers []string
	}{
		{`{"x":1,"y":2,"\u0079":3}`, []string{"/x", "/y"}},
		{`{"x":1,"y":{"z":2},"y":{"z":3}}`, []string{"/x", "/y/z"}},
		{`{"x":1,"y":{"z":2,"z":3}}`, []string{"/y", "/y/z"}},
		{`{"x":1,"y":2,"other":"\ud800"}`, []string{"/x", "/y"}},
		{`{"x":1,"y":2} []`, []string{"/x", "/y"}},
		{`{"x":1}`, []string{"/x", "/x"}},
		{`{"x":1}`, []string{"/x", "/x/x"}},
		{`{"x":1}`, []string{"/x", "/missing"}},
		{`{"x":1}`, []string{"/x", "/~2"}},
		{`[1,2]`, []string{"/0", "/01"}},
		{`[1,2,broken]`, []string{"/0", "/1"}},
		{`{"a":[1,2,3],"a":[]}`, []string{"/a/0", "/a/1"}},
		{`[1,2]`, nil},
		{`[0,1,2,3,4,5,6,7,8]`, []string{"/0", "/1", "/2", "/3", "/4", "/5", "/6", "/7", "/8"}},
	} {
		if got, err := SelectJSONValues(t.Context(), []byte(tc.raw), tc.pointers, budget); err == nil || got != nil {
			t.Fatalf("accepted %q, %v: %q, %v", tc.raw, tc.pointers, got, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := SelectJSON(ctx, []byte("[1,2]"), []string{"/0", "/1"}, budget); !errors.Is(err, context.Canceled) || got != "" {
		t.Fatal(got, err)
	}
}

func BenchmarkJSONLookups(b *testing.B) {
	data := []byte(`{"items":[` + strings.Repeat(`{"version":1,"enabled":true},`, 8000) + `null]}`)
	var paths []string
	for i := 0; i < 8; i++ {
		paths = append(paths, fmt.Sprintf("/items/%d/version", i*1000))
	}
	for _, n := range []int{1, 8} {
		b.Run(fmt.Sprintf("%d-per-call", n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				for i := 0; i < len(paths); i += n {
					if _, err := SelectJSON(b.Context(), data, paths[i:i+n], budget); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
