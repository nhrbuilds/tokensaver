package condense

import (
	"bytes"
	"math/rand"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"tokensaver/internal/evidence"
)

func chunkedWrite(w *Writer, data []byte, rng *rand.Rand) []byte {
	for len(data) > 0 {
		n := 1 + rng.Intn(min(len(data), 97))
		if _, err := w.Write(data[:n]); err != nil {
			panic(err)
		}
		data = data[n:]
	}
	return data
}

func posMod(x, n int) int {
	if n <= 0 {
		return 0
	}
	r := x % n
	if r < 0 {
		r += n
	}
	return r
}

// Random byte streams written with no ANSI and no strip come back exactly.
func TestLosslessRoundTripSeeded(t *testing.T) {
	rng := rand.New(rand.NewSource(20261230))
	for iter := 0; iter < 250; iter++ {
		n := rng.Intn(3000)
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(rng.Intn(256))
			if data[i] == 0x1b {
				data[i] = 'x'
			}
		}
		limits := Limits{Chars: 1 + rng.Intn(200), Lines: 1 + rng.Intn(20)}
		w := Alloc("", limits)
		chunkedWrite(w, data, rng)
		if w.Overflowed() {
			t.Fatalf("iter %d: unexpected overflow", iter)
		}
		if w.Clipped() {
			t.Fatalf("iter %d: lossless writer reported clipping", iter)
		}
		text, err := w.FinishChecked()
		if err != nil {
			t.Fatalf("iter %d: %v", iter, err)
		}
		if text != string(data) {
			t.Fatalf("iter %d: round trip differs: got %d bytes want %d", iter, len(text), len(data))
		}
		st := w.Evidence(text)
		if st.Class != evidence.Lossless || st.Truncated || !st.Complete || !st.Exact {
			t.Fatalf("iter %d: lossless status %+v", iter, st)
		}
		if st.OriginalBytes != int64(len(data)) || st.ReturnedBytes != int64(len(text)) {
			t.Fatalf("iter %d: status sizes %+v", iter, st)
		}
	}
}

// With strip off, even ESC sequences and arbitrary binary bytes survive the
// lossless writer unchanged.
func TestLosslessRoundTripBinaryWithEscapes(t *testing.T) {
	rng := rand.New(rand.NewSource(5150))
	for iter := 0; iter < 120; iter++ {
		n := rng.Intn(2000)
		data := make([]byte, n)
		for i := range data {
			data[i] = byte(rng.Intn(256))
		}
		w := Alloc("", Limits{Chars: 50, Lines: 5, Strip: false})
		for off := 0; off < len(data); {
			step := 1 + rng.Intn(min(len(data)-off, 13))
			w.Write(data[off : off+step])
			off += step
		}
		text, err := w.FinishChecked()
		if err != nil || text != string(data) {
			t.Fatalf("iter %d: lossless strip=false changed bytes: err=%v len %d/%d", iter, err, len(text), len(data))
		}
	}
}

// ANSI escapes split across writes are removed exactly, leaving every other
// byte in place.
func TestLosslessANSISplitAcrossWrites(t *testing.T) {
	input := "\x1b[1;31mFAIL\x1b[0m after\n" +
		"osc:\x1b]0;title\x07kept\n" +
		"st:\x1b]8;;https://example\x1b\\link\x1b]8;;\x1b\\\n" +
		"plain caf\u00e9 \u6f22\u5b57 \U0001f642 line\n" +
		"two"
	want := "FAIL after\nosc:kept\nst:link\nplain caf\u00e9 \u6f22\u5b57 \U0001f642 line\ntwo"
	if got := string(stripANSI([]byte(input))); got != want {
		t.Fatalf("stripANSI sanity: got %q want %q", got, want)
	}
	for i := 0; i <= len(input); i++ {
		w := Alloc("", Limits{Chars: 1000, Lines: 100, Strip: true})
		if _, err := w.Write([]byte(input[:i])); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(input[i:])); err != nil {
			t.Fatal(err)
		}
		if w.Overflowed() {
			t.Fatalf("split %d: overflow", i)
		}
		text, err := w.FinishChecked()
		if err != nil || text != want {
			t.Fatalf("split %d: err=%v got %q want %q", i, err, text, want)
		}
	}
	rng := rand.New(rand.NewSource(99))
	for iter := 0; iter < 120; iter++ {
		w := Alloc("", Limits{Chars: 1000, Lines: 100, Strip: true})
		rest := []byte(input)
		for len(rest) > 0 {
			n := 1 + rng.Intn(len(rest))
			w.Write(rest[:n])
			rest = rest[n:]
		}
		if got := w.Finish(); got != want {
			t.Fatalf("iter %d: got %q want %q", iter, got, want)
		}
	}
	// Tiny escapes, one split per byte.
	for _, tc := range []struct{ in, want string }{
		{"\x1b[31mX\x1b[0m\n", "X\n"},
		{"a\x1b]0;t\x07b", "ab"},
		{"a\x1b]0;t\x1b\\b", "ab"},
	} {
		for i := 0; i <= len(tc.in); i++ {
			w := Alloc("", Limits{Chars: 100, Lines: 10, Strip: true})
			w.Write([]byte(tc.in[:i]))
			w.Write([]byte(tc.in[i:]))
			if got := w.Finish(); got != tc.want {
				t.Fatalf("%q split %d: got %q want %q", tc.in, i, got, tc.want)
			}
		}
	}
}

func TestLosslessCeilingBoundary(t *testing.T) {
	unit := []byte("0123456789abcdef")
	exact := bytes.Repeat(unit, LosslessCeiling/len(unit))
	w := Alloc("", Limits{Chars: 100, Lines: 10})
	for off := 0; off < len(exact); off += 64 << 10 {
		end := min(off+(64<<10), len(exact))
		w.Write(exact[off:end])
	}
	if w.Overflowed() {
		t.Fatal("writing exactly the ceiling must not overflow")
	}
	if w.Clipped() {
		t.Fatal("lossless writer must not clip")
	}
	text, err := w.FinishChecked()
	if err != nil || len(text) != len(exact) || !bytes.Equal([]byte(text), exact) {
		t.Fatalf("ceiling round trip: err=%v got %d bytes want %d", err, len(text), len(exact))
	}
	if st := w.Evidence(text); st.Truncated || !st.Complete {
		t.Fatalf("status at ceiling %+v", st)
	}

	w2 := Alloc("", Limits{Chars: 100, Lines: 10})
	w2.Write(exact[:LosslessCeiling/2])
	w2.Write(exact[LosslessCeiling/2:])
	w2.Write([]byte("!"))
	if !w2.Overflowed() {
		t.Fatal("ceiling+1 must overflow")
	}
	if got := w2.Finish(); got != "" {
		t.Fatalf("overflowed writer returned %d bytes", len(got))
	}
	st := w2.Evidence("")
	if !st.Truncated || st.Complete || st.Warning() == "" {
		t.Fatalf("overflow status %+v", st)
	}
}

// A heuristic view that drops content must say so through Clipped and through
// the status contract, even when the drop is a single line or a single
// over-long line.
func TestHeuristicMarksClippedWhenItDropsContent(t *testing.T) {
	cases := []struct {
		name   string
		limits Limits
		input  string
	}{
		{"one-line-over", Limits{Chars: 1000, Lines: 4}, "l1\nl2\nl3\nl4\nl5\n"},
		{"chars-over-no-tail", Limits{Chars: 50, Lines: 4}, strings.Repeat("a", 40) + "\n" + strings.Repeat("b", 40) + "\n"},
		{"single-long-line", Limits{Chars: 20, Lines: 4}, strings.Repeat("x", 100) + "\n"},
		{"lines-over-two", Limits{Chars: 1000, Lines: 2}, "a\nb\nc\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := Heuristic(tc.limits)
			w.Write([]byte(tc.input))
			text := w.Finish()
			if text == tc.input {
				t.Fatalf("expected the view to drop content, got the whole input")
			}
			if !w.Clipped() {
				t.Fatalf("Clipped() = false although the view dropped content: %q", text)
			}
			st := w.Evidence(text)
			if !st.Truncated || st.Complete || st.Warning() == "" {
				t.Fatalf("status marks an incomplete view complete: %+v", st)
			}
		})
	}
}

func randomCondenseInput(rng *rand.Rand) []byte {
	switch rng.Intn(4) {
	case 0:
		n := rng.Intn(800)
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(rng.Intn(256))
		}
		return b
	case 1:
		var b strings.Builder
		for i := 0; i < rng.Intn(40); i++ {
			if i%7 == 3 {
				b.WriteString(strings.Repeat("long-", 40))
			} else {
				b.WriteString("ordinary output line with words")
			}
			b.WriteByte('\n')
		}
		if rng.Intn(2) == 0 {
			b.WriteString("error src/x.go:42:1 broken")
		}
		return []byte(b.String())
	case 2:
		var b strings.Builder
		for i := 0; i < rng.Intn(10); i++ {
			b.WriteString("\x1b[32mok\x1b[0m line  \r\n\n")
		}
		b.WriteString("tail without newline")
		return []byte(b.String())
	default:
		var b strings.Builder
		for i := 0; i < rng.Intn(6); i++ {
			b.WriteString("line\r\n")
		}
		return []byte(b.String())
	}
}

// Seeded property loop over both writers: the lossless writer never loses or
// grows bytes, both writers keep their bounds and status fields consistent,
// and Truncated is always true when Clipped or Overflowed is.
func TestWriterPropertySeeded(t *testing.T) {
	rng := rand.New(rand.NewSource(424242))
	for iter := 0; iter < 200; iter++ {
		data := randomCondenseInput(rng)
		limits := Limits{Chars: 1 + rng.Intn(160), Lines: 1 + rng.Intn(12), Strip: rng.Intn(2) == 0}

		lw := Alloc("", limits)
		chunkedWrite(lw, data, rng)
		text, err := lw.FinishChecked()
		if err != nil {
			t.Fatalf("iter %d: lossless error: %v", iter, err)
		}
		if lw.Overflowed() {
			t.Fatalf("iter %d: unexpected overflow with %d bytes", iter, len(data))
		}
		if len(text) > len(data) {
			t.Fatalf("iter %d: lossless output grew: %d > %d", iter, len(text), len(data))
		}
		if !limits.Strip && text != string(data) {
			t.Fatalf("iter %d: lossless strip=false changed bytes (limits %+v)", iter, limits)
		}
		lst := lw.Evidence(text)
		if lst.Class != evidence.Lossless {
			t.Fatalf("iter %d: class %v", iter, lst.Class)
		}
		if lst.Complete == lst.Truncated {
			t.Fatalf("iter %d: inconsistent completeness %+v", iter, lst)
		}
		if lst.Truncated && !(lw.Clipped() || lw.Overflowed()) {
			t.Fatalf("iter %d: lossless non-overflow marked truncated %+v", iter, lst)
		}
		if lw.Clipped() || lw.Overflowed() {
			if !lst.Truncated {
				t.Fatalf("iter %d: clipped/overflowed not truncated %+v", iter, lst)
			}
		}
		wantExact := lst.Complete && lst.Class == evidence.Lossless && int64(len(text)) == lst.OriginalBytes
		if lst.Exact != wantExact {
			t.Fatalf("iter %d: Exact inconsistency %+v", iter, lst)
		}
		if lst.OriginalBytes != int64(len(data)) || lst.ReturnedBytes != int64(len(text)) {
			t.Fatalf("iter %d: size fields %+v", iter, lst)
		}

		hw := Heuristic(limits)
		chunkedWrite(hw, data, rng)
		htext := hw.Finish()
		if !utf8.ValidString(htext) {
			t.Fatalf("iter %d: heuristic invalid UTF-8: %q", iter, htext)
		}
		if got := utf8.RuneCountInString(htext); got > limits.Chars {
			t.Fatalf("iter %d: heuristic chars %d > %d (%q)", iter, got, limits.Chars, htext)
		}
		if lines := 1 + strings.Count(htext, "\n"); lines > limits.Lines {
			t.Fatalf("iter %d: heuristic lines %d > %d (%q)", iter, lines, limits.Lines, htext)
		}
		hst := hw.Evidence(htext)
		if hst.Class != evidence.Heuristic {
			t.Fatalf("iter %d: heuristic class %v", iter, hst.Class)
		}
		if hst.Complete == hst.Truncated || hst.Exact {
			t.Fatalf("iter %d: heuristic status inconsistency %+v", iter, hst)
		}
		if hw.Clipped() || hw.Overflowed() {
			if !hst.Truncated {
				t.Fatalf("iter %d: heuristic clipped/overflowed not truncated %+v", iter, hst)
			}
		}
		if hst.OriginalBytes != int64(len(data)) || hst.ReturnedBytes != int64(len(htext)) {
			t.Fatalf("iter %d: heuristic size fields %+v", iter, hst)
		}
	}
}

// Multi-megabyte input through the bounded writer stays bounded in output and
// time and keeps the start, the end and the omission marker.
func TestHeuristicLargeInputBounded(t *testing.T) {
	limit := 4 << 20
	firstLine := "progress line with some payload ...................."
	var chunk strings.Builder
	for i := 0; i < 4096; i++ {
		chunk.WriteString(firstLine)
		chunk.WriteByte('\n')
	}
	chunkBytes := []byte(chunk.String())
	w := Heuristic(Limits{Chars: 400, Lines: 12})
	start := time.Now()
	written := 0
	for written < limit {
		w.Write(chunkBytes)
		written += len(chunkBytes)
	}
	lastLine := "FINAL END MARKER"
	w.Write([]byte(lastLine + "\n"))
	text := w.Finish()
	elapsed := time.Since(start)
	if written < 3<<20 {
		t.Fatalf("only wrote %d bytes", written)
	}
	if elapsed > 10*time.Second*time.Duration(raceFactor) {
		t.Fatalf("writer took %v for %d bytes", elapsed, written)
	}
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > 400 || 1+strings.Count(text, "\n") > 12 {
		t.Fatalf("large output not bounded: %d runes, %d lines", utf8.RuneCountInString(text), 1+strings.Count(text, "\n"))
	}
	if !strings.Contains(text, "omitted") {
		t.Fatalf("middle omission marker missing: %q", text)
	}
	if !strings.HasPrefix(text, "progress line") {
		t.Fatalf("start missing: %q", text)
	}
	if !strings.HasSuffix(text, lastLine) {
		t.Fatalf("end missing: %q", text)
	}
	if !w.Clipped() {
		t.Fatal("large input must mark clipped")
	}
	if st := w.Evidence(text); !st.Truncated || st.Complete {
		t.Fatalf("status %+v", st)
	}
}

func FuzzWriter(f *testing.F) {
	f.Add([]byte("plain line one\nplain line two\n"), uint8(0), 3, 80, 5, false)
	f.Add([]byte("a\x1b[31mred\x1b[0m\nb\n"), uint8(1), 1, 40, 3, true)
	f.Add([]byte("a\xff\x00b\rc\r\n"), uint8(0), 2, 20, 4, false)
	f.Add([]byte(strings.Repeat("x", 300)), uint8(2), 7, 30, 4, false)
	f.Add([]byte("error: bad\n"+strings.Repeat("noise\n", 40)+"FATAL x.go:1:2\n"), uint8(1), 5, 60, 6, false)
	f.Fuzz(func(t *testing.T, data []byte, mode uint8, split int, chars int, lines int, strip bool) {
		if len(data) > 1<<20 {
			t.Skip("oversized fuzz input")
		}
		limits := Limits{
			Chars: 1 + posMod(chars, 256),
			Lines: 1 + posMod(lines, 32),
			Strip: strip,
		}
		var w *Writer
		switch mode % 3 {
		case 0:
			w = Alloc("", limits)
		case 1:
			w = Heuristic(limits)
		default:
			w = Heuristic(limits)
			w.Compact = true
		}
		n := len(data)
		if n == 0 {
			w.Write(nil)
		} else {
			cut := posMod(split, n)
			step := 1 + posMod(split>>3, 37)
			if cut == 0 || step == 1 {
				w.Write(data)
			} else {
				for off := 0; off < n; off += step {
					w.Write(data[off:min(off+step, n)])
				}
			}
		}
		text, err := w.FinishChecked()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if w.lossless && !limits.Strip {
			if w.Overflowed() {
				if text != "" {
					t.Fatalf("overflow returned %d bytes", len(text))
				}
			} else if text != string(data) {
				t.Fatalf("lossless round trip changed bytes")
			}
		}
		if w.lossless && limits.Strip && !w.Overflowed() && len(text) > len(data) {
			t.Fatalf("strip grew output: %d > %d", len(text), len(data))
		}
		if !w.lossless {
			if !utf8.ValidString(text) {
				t.Fatalf("invalid UTF-8 output: %q", text)
			}
			if utf8.RuneCountInString(text) > limits.Chars {
				t.Fatalf("chars bound exceeded: %d > %d", utf8.RuneCountInString(text), limits.Chars)
			}
			if 1+strings.Count(text, "\n") > limits.Lines {
				t.Fatalf("line bound exceeded: %d > %d", 1+strings.Count(text, "\n"), limits.Lines)
			}
		}
		if (w.Clipped() || w.Overflowed()) && !w.Evidence(text).Truncated {
			t.Fatalf("clipped/overflowed writer status is not truncated")
		}
	})
}
