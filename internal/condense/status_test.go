package condense

import (
	"strings"
	"testing"

	"tokensaver/internal/evidence"
)

func TestLosslessWriterIsComplete(t *testing.T) {
	w := Alloc("", Limits{Chars: 8000, Lines: 200})
	input := "line one\nline two\n"
	w.Write([]byte(input))
	text, err := w.FinishChecked()
	if err != nil {
		t.Fatal(err)
	}
	s := w.Evidence(text)
	if s.Class != evidence.Lossless || !s.Complete || !s.Exact || s.Truncated || s.Warning() != "" {
		t.Fatalf("lossless status %+v", s)
	}
	if s.OriginalBytes != int64(len(input)) || s.ReturnedBytes != int64(len(text)) {
		t.Fatalf("sizes %+v", s)
	}
}

func TestOverflowedLosslessWriterIsIncomplete(t *testing.T) {
	w := Alloc("", Limits{Chars: 100, Lines: 10})
	big := strings.Repeat("a line that keeps going\n", LosslessCeiling/16+64)
	if _, err := w.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	if !w.Overflowed() {
		t.Fatal("expected the lossless writer to report overflow")
	}
	text, _ := w.FinishChecked()
	s := w.Evidence(text)
	if !s.Truncated || s.Complete || s.Warning() == "" {
		t.Fatalf("overflow status %+v", s)
	}
	if s.Class != evidence.Lossless {
		t.Fatalf("an Alloc writer stays lossless: %+v", s)
	}
}

func TestHeuristicWriterReportsHeuristic(t *testing.T) {
	w := Heuristic(Limits{Chars: 200, Lines: 4})
	var b strings.Builder
	for i := 0; i < 50; i++ {
		b.WriteString("ordinary output line number " + strings.Repeat("x", 10) + "\n")
	}
	w.Write([]byte(b.String()))
	text := w.Finish()
	s := w.Evidence(text)
	if s.Class != evidence.Heuristic {
		t.Fatalf("class %v", s.Class)
	}
	if s.Complete || s.Exact || s.Warning() == "" {
		t.Fatalf("a clipped heuristic view must be incomplete and warn: %+v", s)
	}
	if s.OmittedLines <= 0 {
		t.Fatalf("expected omitted lines to be counted: %+v", s)
	}
}
