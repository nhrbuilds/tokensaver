package guard

import (
	"fmt"
	"strings"
	"testing"
)

func TestCycleDecoder(t *testing.T) {
	view := "start\n[cycles 11 × 2 lines, advance together]\nid ⟨015..005 step -1⟩, state=⟨cycle 00 10 02⟩\nseq ⟨9..39 step +3 right 3⟩\nend\n"
	raw := "start\n"
	for i := 0; i < 11; i++ {
		raw += fmt.Sprintf("id %03d, state=%s\nseq %3d\n", 15-i, []string{"00", "10", "02"}[i%3], 9+3*i)
	}
	raw += "end\n"
	if got, ok := ExpandCycles(view, len(raw)); !ok || got != raw || !ExactCycles(raw, view) {
		t.Fatal(got)
	}
	for _, limit := range []int{-1, 0, len(raw) - 1} {
		if got, ok := ExpandCycles(view, limit); ok || got != "" {
			t.Fatal("returned partial output")
		}
	}
	if ExactCycles(raw+"\n", view) || ExactCycles(raw, strings.Replace(view, "00 10", "00 11", 1)) {
		t.Fatal("accepted changed value")
	}
	for _, bad := range [][2]string{
		{"cycles 11", "cycles 011"}, {"cycles 11", "cycles 4097"}, {"× 2", "× 3"},
		{"cycle 00 10 02", "cycle 0"}, {"cycle 00 10 02", "cycle 1 2 3 4 5 6"},
		{"cycle 00 10 02", "cycle 1  2"}, {"cycle 00 10 02", "cycle 12 -1"},
		{"cycle 00 10 02", "1..11 step +1"}, {"cycle 00 10 02", "cycle 1111111111 2"},
		{"005 step", "004 step"}, {"005 step", "5 step"}, {"right 3", "right 999999999"},
		{"step -1", "step 0"}, {"step -1", "step +1"}, {"id ", "[cycles "},
		{"state=", "state=⟨"}, {"end\n", "end"}, {"state=", strings.Repeat("⟨cycle 4 5⟩", 17)},
	} {
		if got, ok := ExpandCycles(strings.Replace(view, bad[0], bad[1], 1), 1024); ok || got != "" {
			t.Fatal("accepted malformed data", bad)
		}
	}
}
