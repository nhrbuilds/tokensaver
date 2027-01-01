package lazyre

import "testing"

func TestCompilesOnFirstUse(t *testing.T) {
	r := New(`a(b+)`)
	if r.re != nil {
		t.Fatal("compiled before use")
	}
	if got := r.FindStringSubmatch("xabbx"); len(got) != 2 || got[1] != "bb" {
		t.Fatalf("got %q", got)
	}
	first := r.Regexp()
	if r.Regexp() != first {
		t.Fatal("compiled twice")
	}
}
