package analyze

import (
	"strings"
	"testing"
)

// pip prints the same table on Windows with CRLF line endings; the reducer
// must treat both forms identically.
func TestPipListHandlesCRLF(t *testing.T) {
	lf := "Package   Version\n-------   -------\nabsl-py   2.5.1\npyyaml    6.0.1\n"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	a := reducePipList([]byte(lf))
	b := reducePipList([]byte(crlf))
	if a.Text == "" {
		t.Fatal("LF pip list was not reduced")
	}
	if b.Text != a.Text {
		t.Fatalf("CRLF changed the reduction:\nLF:\n%s\nCRLF:\n%s", a.Text, b.Text)
	}
	for _, want := range []string{"absl-py 2.5.1", "pyyaml 6.0.1"} {
		if !strings.Contains(b.Text, want) {
			t.Errorf("CRLF view lost %q:\n%s", want, b.Text)
		}
	}
}
