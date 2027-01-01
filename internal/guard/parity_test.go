package guard

import "testing"

// Requirement 2.7: a word that only starts with "err" is not a diagnostic,
// while npm's ERR! still is.
func TestErrPrefixedWords(t *testing.T) {
	for _, c := range []struct {
		line string
		want bool
	}{
		{"go: downloading golang.org/x/sync/errgroup v0.1.0", false},
		{`level=info msg="request done" err=nil`, false},
		{"docs: add erratum for chapter 3", false},
		{"npm ERR! code ELIFECYCLE", true},
	} {
		if got := HasDiagnostic([]byte(c.line)); got != c.want {
			t.Errorf("HasDiagnostic(%q) = %v, want %v", c.line, got, c.want)
		}
	}
}
