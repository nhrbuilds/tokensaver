package condense

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// The default writer is lossless: every input line survives, including the
// diagnostic a bounded head/tail summary used to be able to drop.
func TestLosslessKeepsEverything(t *testing.T) {
	input := "first\n" + strings.Repeat("noise\n", 500) + "error src/x.go:42:1\n" + strings.Repeat("noise\n", 500) + "last\n"
	w := Alloc("", Limits{120, 8, false})
	for i := 0; i < len(input); i += 7 {
		w.Write([]byte(input[i:min(i+7, len(input))]))
	}
	if w.Overflowed() {
		t.Fatal("small input must not overflow")
	}
	got := w.Finish()
	for _, want := range []string{"first", "error src/x.go:42:1", "last", strings.Repeat("noise\n", 500)} {
		if !strings.Contains(got, want) {
			t.Fatal("lossless output dropped content")
		}
	}
	if strings.Contains(got, "omitted") {
		t.Fatal("lossless output must not carry an omission marker")
	}
	if w.Original != int64(len(input)) {
		t.Fatal(w.Original)
	}
}

// The bounded heuristic is still reachable, but only through the explicit
// constructor. It keeps the diagnostic and marks the cut.
func TestHeuristicKeepsDiagnostic(t *testing.T) {
	input := "first\n" + strings.Repeat("noise\n", 500) + "error src/x.go:42:1\n" + strings.Repeat("noise\n", 500) + "last\n"
	w := Heuristic(Limits{120, 8, false})
	w.Write([]byte(input))
	got := w.Finish()
	for _, want := range []string{"first", "error src/x.go:42:1", "omitted", "last"} {
		if !strings.Contains(got, want) {
			t.Fatal(got)
		}
	}
}

// The default writer strips nothing but ANSI; blank lines and trailing spaces
// are content it keeps.
func TestLosslessDefaultKeepsWhitespace(t *testing.T) {
	w := Alloc("", Limits{100, 10, false})
	w.Write([]byte("\x1b[32mOK\x1b[0m\r\n\n\nnext"))
	if got := w.Finish(); got != "\x1b[32mOK\x1b[0m\r\n\n\nnext" {
		t.Fatalf("default must keep whitespace: %q", got)
	}
}

// The explicit --strip-noise request removes ANSI, trailing spaces and
// repeated blank lines, and its ANSI stripping spans write boundaries.
func TestLosslessStripNoise(t *testing.T) {
	w := Alloc("", Limits{100, 10, true})
	w.Write([]byte("a\x1b[3"))
	w.Write([]byte("1mRED\x1b[0m  \r\n\n\n\nnext \n"))
	if got := w.Finish(); got != "aRED\n\nnext\n" {
		t.Fatalf("%q", got)
	}
}

func TestLosslessCeiling(t *testing.T) {
	w := Alloc("", Limits{8000, 200, false})
	w.Write([]byte(strings.Repeat("x", LosslessCeiling+1)))
	if !w.Overflowed() {
		t.Fatal("a write past the ceiling must report overflow")
	}
	if got := w.Finish(); got != "" {
		t.Fatalf("an overflowed writer returns nothing, got %d bytes", len(got))
	}
}

func TestNoise(t *testing.T) {
	w := Heuristic(Limits{100, 10, true})
	w.Write([]byte("\x1b[32mOK\x1b[0m \r\n\n\nnext"))
	if got := w.Finish(); got != "OK\n\nnext" {
		t.Fatalf("%q", got)
	}
}

func TestLongLine(t *testing.T) {
	w := Heuristic(Limits{64, 5, false})
	for range 20000 {
		w.Write([]byte("🍵"))
	}
	w.Write([]byte("end"))
	if s := w.Finish(); !strings.HasSuffix(s, "end") || !strings.HasPrefix(s, "🍵") {
		t.Fatal(s)
	}
}

func TestBounds(t *testing.T) {
	for chars := 1; chars <= 100; chars++ {
		for lines := 1; lines <= 10; lines++ {
			w := Heuristic(Limits{chars, lines, false})
			w.Write([]byte(strings.Repeat("error\n界\xfflong line\n", 30)))
			got := w.Finish()
			if !utf8.ValidString(got) || utf8.RuneCountInString(got) > chars || 1+strings.Count(got, "\n") > lines {
				t.Fatalf("%d %d %q", chars, lines, got)
			}
		}
	}
}

// A lossless writer keeps invalid UTF-8 and NUL bytes exactly: the accuracy
// guarantee covers binary-ish output too, and the never-worse guard, not the
// condenser, decides whether to fall back.
func TestLosslessKeepsInvalidBytes(t *testing.T) {
	raw := []byte("a\xffb\x00c\n")
	w := Alloc("", Limits{8000, 200, false})
	w.Write(raw)
	if got := w.Finish(); got != string(raw) {
		t.Fatalf("lossless changed bytes: %q", got)
	}
}

func TestErrorBudget(t *testing.T) {
	got := WithError(errors.New("exit status 7"), "diagnostic\nother", Limits{20, 2, false})
	if got != "exit status 7\ndiagn…" {
		t.Fatal(got)
	}
}

// TestZeroCharsRegression guards a hang: before the clamp, Limits.Chars == 0
// made Write loop forever (window 0, take 0). A library caller building a
// server Config with zero limits hit this; the CLI always clamps. The same
// reasoning covers a zero line limit in every combination.
func TestZeroCharsRegression(t *testing.T) {
	for _, limits := range []Limits{
		{Chars: 0, Lines: 0},
		{Chars: 100, Lines: 0},
		{Chars: 0, Lines: 5},
	} {
		done := make(chan string, 1)
		go func(l Limits) {
			w := Heuristic(l)
			w.Write([]byte("out\n"))
			w.Write([]byte("more\n"))
			done <- w.Finish()
		}(limits)
		select {
		case got := <-done:
			if !utf8.ValidString(got) {
				t.Fatalf("%+v: invalid utf8 %q", limits, got)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%+v: Write did not return (hang)", limits)
		}
	}
}

func TestWarningFlood(t *testing.T) {
	for _, lines := range []int{1, 2, 10, 200} {
		w := Heuristic(Limits{8000, lines, false})
		warnings := strings.Repeat("WARN dependency deprecated\n", 600)
		w.Write([]byte(warnings + "FATAL src/parser.go:89:3: invalid frame\n" + warnings))
		if got := w.Finish(); !strings.Contains(got, "FATAL src/parser.go:89:3: invalid frame") {
			t.Fatalf("lost fatal diagnostic with %d lines", lines)
		}
	}
}

func TestMatchAcrossChunks(t *testing.T) {
	for _, n := range []int{0, 100, 508, 511, 512, 32767, 100000} {
		w := Heuristic(Limits{64, 4, false})
		w.Match = "invoice_region"
		input := "skip\n" + strings.Repeat("x", n) + "invoice_region = cobalt-west-7" + strings.Repeat("x", 1000)
		for i := 0; i < len(input); i += 17 {
			w.Write([]byte(input[i:min(i+17, len(input))]))
		}
		got := w.Finish()
		if !strings.HasPrefix(got, "2: ") || !strings.Contains(got, "invoice_region = cobalt-west-7") || utf8.RuneCountInString(got) > 64 {
			t.Fatalf("offset %d: %q", n, got)
		}
	}
}

// A lossless literal lookup returns the whole matching line, never a window
// that could hide the value being searched for.
func TestLosslessMatchWholeLine(t *testing.T) {
	w := Alloc("invoice_region", Limits{64, 4, false})
	w.Write([]byte("skip\ninvoice_region = cobalt-west-7\nother"))
	got := w.Finish()
	if got != "2: invoice_region = cobalt-west-7" {
		t.Fatalf("%q", got)
	}
}

func TestGoFailureAndTimestamps(t *testing.T) {
	w := Heuristic(Limits{1000, 20, false})
	filler := strings.Repeat("09:11:12 running case\n", 400)
	w.Write([]byte(filler + "  price_test.go:9: got 6119 want 4229\n" + filler + "--- FAIL: TestCharge/cart211\n" + filler))
	got := w.Finish()
	for _, s := range []string{"price_test.go:9: got 6119 want 4229", "TestCharge/cart211"} {
		if !strings.Contains(got, s) {
			t.Fatal(got)
		}
	}
}

func TestDenseMatchRefusesWithoutPartialText(t *testing.T) {
	w := Alloc("x", Limits{Chars: 200, Lines: 2})
	w.Write([]byte(strings.Repeat("x\n", 10000)))
	if text, err := w.FinishChecked(); err == nil || text != "" || !strings.Contains(err.Error(), "budget") {
		t.Fatal(text, err)
	}
}
