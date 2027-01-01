package guard

import (
	"strings"
	"testing"
)

func TestSeriesReplayMixedSteps(t *testing.T) {
	view := "begin\r\n[repeat 4 × 2 lines, ranges together]\nslot ⟨008..014 step +2⟩\r\ncount=⟨11..2 step -3⟩\r\n"
	raw := "begin\r\nslot 008\r\ncount=11\r\nslot 010\r\ncount=8\r\nslot 012\r\ncount=5\r\nslot 014\r\ncount=2\r\n"
	if !ExactSeries(raw, view) {
		t.Fatal("rejected complete series")
	}
	if got, ok := ExpandSeries(view, len(raw)); !ok || got != raw {
		t.Fatal(got)
	}
	if got, ok := ExpandSeries(view, len(raw)-1); ok || got != "" {
		t.Fatal("leaked partial expansion")
	}
	for _, s := range []string{raw + "\n", raw[:len(raw)-1], strings.Replace(raw, "012", "013", 1)} {
		if ExactSeries(s, view) {
			t.Fatal("missed mutation")
		}
	}
	for _, s := range []string{
		strings.Replace(view, "014", "14", 1),
		strings.Replace(view, "step +2", "step +3", 1),
		strings.Replace(view, " step -3", "", 1),
		strings.Replace(view, "ranges together", "ranges +1 together", 1),
		strings.Replace(view, "11..2", "11..02", 1),
		strings.Replace(view, "11..2", "11..1", 1),
		strings.Replace(view, "× 2", "× 3", 1),
		"[repeat 4 × 1 lines]\n",
		"[repeat 4 × 1 lines]\n[repeat 4 × 1 lines]\nx",
		"[repeat 4 × 1 lines, ranges +1 together]\nno field",
		"[repeat 100000 × 1 lines]\n123",
		"[repeat 4 × 1 lines, ranges together]\n⟨1..1 step +0⟩",
		"[repeat 4 × 1 lines, ranges together]\n⟨1..4 step +1⟩⟨",
	} {
		if got, ok := ExpandSeries(s, 128); ok || got != "" {
			t.Errorf("accepted %q", s)
		}
	}
	if ExactSeries("a\na\na\na", "[repeat 4 × 1 lines]\na\n") {
		t.Fatal("lost final LF")
	}
}

func TestSeriesLargeIntegers(t *testing.T) {
	s := "[repeat 4 × 1 lines, ranges together]\n⟨0..2999999997 step +999999999⟩"
	if !ExactSeries("0\n999999999\n1999999998\n2999999997", s) {
		t.Fatal("step overflow")
	}
}

func TestTableExpansionBounds(t *testing.T) {
	view := "[rows 6, substitute columns left to right]\nname=⟨1⟩ id=⟨2⟩\n" + strings.Repeat("aa_1 054\n", 6)
	raw := strings.Repeat("name=aa_1 id=054\n", 6)
	if got, ok := ExpandPacked(view, len(raw), true); !ok || got != raw {
		t.Fatal(ok, got)
	}
	if got, ok := ExpandPacked(view, len(raw)-1, true); ok || got != "" {
		t.Error("leaked partial text")
	}
	for _, bad := range []string{strings.Replace(view, "aa_1", "aa-1", 1), strings.Replace(view, "6,", "20001,", 1), view[:len(view)-1], strings.Replace(view, "aa_1", "[repeat", 1), strings.Replace(view, "aa_1 054", "aa_1 054 extra", 1)} {
		if got, ok := ExpandPacked(bad, 1<<20, true); ok || got != "" {
			t.Error("accepted malformed table")
		}
	}
}
