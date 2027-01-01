package run

import (
	"testing"

	"tokensaver/internal/evidence"
)

// summarize derives the completeness contract from fields the runner already
// recorded; the tests pin each path.
func TestSummarizePath(t *testing.T) {
	cases := []struct {
		name  string
		s     Summary
		class evidence.Class
		trunc bool
		exact bool
		recov bool
	}{
		{"passthrough", Summary{Original: 100, Returned: 100, Filter: ""}, evidence.Lossless, false, true, false},
		{"generic", Summary{Original: 100, Returned: 100, Filter: "generic"}, evidence.Lossless, false, true, false},
		{"pack", Summary{Original: 400, Returned: 80, Filter: "pack", Stored: true}, evidence.Lossless, false, false, true},
		{"analyzer cut", Summary{Original: 400, Returned: 80, Filter: "go-test", Stored: true}, evidence.EvidencePreserving, true, false, true},
		{"filter cut without store", Summary{Original: 400, Returned: 80, Filter: "make"}, evidence.EvidencePreserving, true, false, false},
		{"guarded falls back to raw", Summary{Original: 400, Returned: 400, Filter: "go-test", Guarded: true}, evidence.EvidencePreserving, false, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := summarize(c.s)
			if s.Class != c.class || s.Truncated != c.trunc || s.Exact != c.exact || s.Recoverable != c.recov {
				t.Fatalf("status %+v", s)
			}
			if s.Complete == s.Truncated {
				t.Fatalf("Complete and Truncated must be opposite: %+v", s)
			}
			if s.Truncated && s.Warning() == "" {
				t.Fatalf("a truncated outcome must disclose: %+v", s)
			}
			if !s.Truncated && s.Warning() != "" {
				t.Fatalf("a complete outcome must stay quiet: %+v", s)
			}
		})
	}
}
