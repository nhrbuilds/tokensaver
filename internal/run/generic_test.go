package run

import (
	"bytes"
	"testing"

	"tokensaver/internal/condense"
	"tokensaver/internal/filters"
)

func TestGenericView(t *testing.T) {
	raw := []byte("\x1b[31mFAIL\x1b[0m \t\n\n\ncontext without newline")
	before := bytes.Clone(raw)
	for _, strip := range []bool{false, true} {
		o := Options{Limits: condense.Limits{Chars: 1, Lines: 1, Strip: strip}}
		got, ok := o.condense(filters.Decision{}, raw, 1)
		want := before
		if strip {
			want = []byte("FAIL\n\ncontext without newline")
		}
		if !ok || !bytes.Equal(got, want) || !bytes.Equal(raw, before) {
			t.Fatalf("strip=%v got %q raw %q", strip, got, raw)
		}
		if _, ok := o.condense(filters.Decision{}, make([]byte, condense.LosslessCeiling+1), 1); ok {
			t.Fatal("unexpected candidate over ceiling")
		}
	}
}

func BenchmarkGenericView(b *testing.B) {
	raw := bytes.Repeat([]byte("0123456789abcde\n"), 1<<16)
	var o Options
	b.ReportAllocs()
	for b.Loop() {
		if got, ok := o.condense(filters.Decision{}, raw, 0); !ok || len(got) != len(raw) {
			b.Fatal("missing output")
		}
	}
}
