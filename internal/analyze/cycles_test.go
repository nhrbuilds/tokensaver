package analyze

import (
	"fmt"
	"strings"
	"testing"
	"tokensaver/internal/guard"
)

func cycleFixture(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "INFO order=%04d task=%5d lane=%02d queue=%2d\n", i, 1720-3*i, i%7, i%12)
		if i == 74 {
			b.WriteString("WARN upstream changed pool\n")
		}
	}
	return b.String()
}

func TestCyclePacking(t *testing.T) {
	raw := cycleFixture(180)
	packed, err := PackKeeping(raw, []string{"order=0042", "order=0117"}, 1)
	if err != nil || !strings.HasPrefix(packed, packPrefix+"v3 ") || !strings.Contains(packed, "WARN upstream changed pool\n") {
		t.Fatal(err, packed)
	}
	for _, i := range []int{41, 42, 43, 116, 117, 118} {
		if !strings.Contains(packed, fmt.Sprintf("INFO order=%04d ", i)) {
			t.Fatalf("lost pinned row %d", i)
		}
	}
	if got, err := UnpackText(packed); err != nil || got != raw {
		t.Fatal(err)
	}
	for _, changed := range []string{strings.Replace(packed, "v3 ", "v2 ", 1), strings.Replace(packed, "cycle 00", "cycle 01", 1), packed + "\n"} {
		if got, err := UnpackText(changed); err == nil || got != "" {
			t.Fatal("accepted changed stream")
		}
	}
	if got, ok := ConsoleSeries([]byte(raw), []byte(raw)); !ok || !guard.ExactCycles(raw, got) || !strings.Contains(got, "WARN upstream changed pool\n") {
		t.Fatal(got)
	}
	for _, bad := range []string{"[cycles 9 × 1 lines, advance together]\n" + raw, strings.TrimSuffix(raw, "\n"), strings.ReplaceAll(raw, "INFO", "ERROR")} {
		if view, ok := ConsoleSeries([]byte(bad), []byte(bad)); ok && strings.Contains(view, "[cycles ") {
			t.Fatal("unsafe cycle", view)
		}
	}
}

func TestCyclePartialAndIrregular(t *testing.T) {
	var b strings.Builder
	for i := range 301 {
		fmt.Fprintf(&b, "file #%04d mode=%d\r\n", i, i%5)
		fmt.Fprintf(&b, "  chunk %02d elapsed=%d\r\n", i%17, i*8)
	}
	raw := strings.Replace(b.String(), "#0147 mode=2", "#0147 mode=8", 1)
	view, ok := CyclicRecords(raw, "Which chunk for file 0205?")
	if !ok || !guard.ExactCycles(raw, view) || !strings.Contains(view, "× 2 lines") || !strings.Contains(view, "file #0205 mode=0\r\n  chunk 01 elapsed=1640\r\n") || !strings.Contains(view, "#0147 mode=8") {
		t.Fatal(view)
	}
	for _, q := range []string{"unknown", "file 99999"} {
		if s, ok := CyclicRecords(raw, q); ok || s != "" {
			t.Fatal("no matching key")
		}
	}
}

func FuzzCycleSequence(f *testing.F) {
	f.Add(uint16(287), uint8(13), uint8(6), uint8(102))
	f.Fuzz(func(t *testing.T, length uint16, a, b, exception uint8) {
		var s strings.Builder
		for i := 0; i < int(length%500)+8; i++ {
			fmt.Fprintf(&s, "entry=%04d amount=%6d state=%2d queue=%02d\n", i, i*9, i%(int(a)%34+1), i%(int(b)%37+1))
			if i == int(exception) {
				s.WriteString("ERROR exception\n")
			}
		}
		raw := s.String()
		packed, err := PackText(raw, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := UnpackText(packed); err != nil || got != raw {
			t.Fatal(err)
		}
	})
}

func TestCycleAlignmentAfterWarning(t *testing.T) {
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "starting worker %04d id=%d\n  processed %d batches\n", i, i%7, i%6)
		if i == 70 {
			b.WriteString("WARN delayed job\n")
		}
	}
	raw := b.String()
	view, ok := CyclicRecords(raw, "Inspect worker 0160")
	if !ok || !guard.ExactCycles(raw, view) || strings.Contains(view, "advance together]\n  processed") || !strings.Contains(view, "starting worker 0160 id=6\n  processed 4 batches") {
		t.Fatal(view)
	}
}

// Alternating rows can agree on the first line of a block while differing
// on every second line. Avoid building or expanding a candidate for each one.
func BenchmarkIrregularPairs(b *testing.B) {
	var s strings.Builder
	for i := range 10000 {
		fmt.Fprintf(&s, "region job_%d busy %05d\ncompleted %05d\n", i, i*i%300, i)
	}
	raw := []byte(s.String())
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for b.Loop() {
		ConsoleSeries(raw, raw)
	}
}
