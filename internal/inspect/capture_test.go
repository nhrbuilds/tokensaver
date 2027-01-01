package inspect

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCaptureLines(t *testing.T) {
	data := []byte("ignored\n\nready λ=007\r\nbuild=failed total=6")
	got, err := CaptureLines(t.Context(), data, []string{`build=(\w+) total=(\d+)`, `ready (λ)=(.+)`, `(?i)READY λ=(\d+)`}, 128)
	want := []Capture{{4, []string{"failed", "6"}}, {3, []string{"λ", "007"}}, {3, []string{"007"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if rows, err := CaptureLines(ctx, data, []string{"(.*)"}, 50); !errors.Is(err, context.Canceled) || rows != nil {
		t.Fatal(rows, err)
	}
}

func TestCaptureRejects(t *testing.T) {
	for _, tc := range []struct {
		text string
		pats []string
	}{
		{"abc", nil}, {"abc", []string{"abc"}}, {"abc", []string{"(abc", "a(b)c"}},
		{"abc", []string{"(abc)", "(def)"}}, {"abc", []string{"(b)"}}, {"abc", []string{"(.*)"}},
		{"abc", []string{"(abc)(d)?"}}, {"abc", []string{"abc(.*)"}},
		{"abc", []string{"a(b)c)|(def"}}, {"abc", []string{"(a)\nbc"}},
		{"abc", []string{"((a{40}){30})"}}, {"abc", []string{strings.Repeat("a", 257)}},
		{"abc", []string{strings.Repeat("(a)", 9)}}, {"abc", make([]string, 9)},
		{"abc\nabc\n", []string{"a(b)c"}}, {"abc\nx\nabc", []string{"(a)bc"}},
		{"ab\x00c", []string{"(.+)"}}, {"\xff", []string{"(.+)"}}, {"x\u202ez", []string{"(.+)"}},
		{"x\x1bz", []string{"(.+)"}}, {"a\rb", []string{"(.+)"}},
		{strings.Repeat("x", 129), []string{"(.+)"}},
		{strings.Repeat("x", 2<<20+1), []string{"(x).*"}},
	} {
		if rows, err := CaptureLines(t.Context(), []byte(tc.text), tc.pats, 128); err == nil || rows != nil {
			t.Errorf("accepted %v on %d bytes", tc.pats, len(tc.text))
		}
	}
}
