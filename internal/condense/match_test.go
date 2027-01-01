package condense

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSparseMatchesAcrossLargeInput(t *testing.T) {
	w := Alloc("needle", Limits{Chars: 100, Lines: 2, Strip: true})
	block := []byte(strings.Repeat("1234567\n", 4096))
	for range 257 {
		w.Write(block)
	}
	w.Write([]byte("\n\nnee"))
	w.Write([]byte("dle \r\nneedle 界"))
	if got, err := w.FinishChecked(); err != nil || got != "1052675: needle \r\n1052676: needle 界" {
		t.Fatalf("large input: %q, %v", got, err)
	}
}

func TestMatchChunkBoundaries(t *testing.T) {
	const body = "\n\n☕️ = test \r\nunrelated\nx☕️"
	const want = "3: ☕️ = test \r\n5: x☕️"
	for i := 0; i <= len(body); i++ {
		w := Alloc("☕️", Limits{Chars: len([]rune(want)), Lines: 2})
		w.Write([]byte(body[:i]))
		w.Write([]byte(body[i:]))
		if got, err := w.FinishChecked(); err != nil || got != want || w.Original != int64(len(body)) {
			t.Fatalf("split %d: %q, %v, %d bytes", i, got, err, w.Original)
		}
	}
}

func BenchmarkLiteralRead(b *testing.B) {
	chunk := []byte(strings.Repeat("INFO stable job\n", 2048))
	end := []byte("needle\n")
	b.SetBytes(int64(128*len(chunk) + len(end)))
	b.ReportAllocs()
	for b.Loop() {
		w := Alloc("needle", Limits{Chars: 100, Lines: 2})
		for range 128 {
			w.Write(chunk)
		}
		w.Write(end)
		if got, err := w.FinishChecked(); err != nil || got != "262145: needle" {
			b.Fatal(got, err)
		}
	}
}

func FuzzLiteralRead(f *testing.F) {
	f.Add("ignore\nfound 1\n\nfound 2\n", "found", uint16(5))
	f.Add("\r\n行 a \r\n行 b \n", "行", uint16(3))
	f.Add("none\n", "absent", uint16(1))
	f.Fuzz(func(t *testing.T, body, literal string, step uint16) {
		if literal == "" || strings.ContainsAny(literal, "\r\n") || len(body) > 65536 {
			t.Skip()
		}
		w := Alloc(literal, Limits{Chars: 4096, Lines: 40})
		for rest := []byte(body); len(rest) > 0; {
			n := min(len(rest), int(step)+1)
			w.Write(rest[:n])
			rest = rest[n:]
		}
		var lines []string
		for i, line := range strings.Split(body, "\n") {
			if strings.Contains(line, literal) {
				lines = append(lines, strconv.Itoa(i+1)+": "+line)
			}
		}
		want := strings.Join(lines, "\n")
		got, err := w.FinishChecked()
		if len(lines) > w.Lines || utf8.RuneCountInString(want) > w.Chars {
			if err == nil || got != "" {
				t.Fatal("expected refusal without partial matches")
			}
			return
		}
		if len(lines) == 0 {
			want = "No matching lines"
		}
		if err != nil || got != want {
			t.Fatalf("got %q (%v), want %q", got, err, want)
		}
	})
}

func TestExactMatchContext(t *testing.T) {
	const body = "skip\n\ncontext\r\n☕ tea\n☕ double\nend\nnext\nmore\n☕ last"
	const want = "2- \n3- context\r\n4: ☕ tea\n5: ☕ double\n6- end\n7- next\n8- more\n9: ☕ last"
	for i := 0; i <= len(body); i++ {
		for _, maxLines := range []int{7, 8} {
			w := Alloc("☕", Limits{Chars: utf8.RuneCountInString(want), Lines: maxLines})
			if err := w.SetMatchContext(2); err != nil {
				t.Fatal(err)
			}
			w.Write([]byte(body[:i]))
			w.Write([]byte(body[i:]))
			got, err := w.FinishChecked()
			if maxLines == 7 {
				if err == nil || got != "" {
					t.Fatal("expected refusal", got, err)
				}
			} else if err != nil || got != want {
				t.Fatalf("at %d: %q, %v", i, got, err)
			}
		}
	}
	for _, near := range []bool{true, false} {
		w := Alloc("hit", Limits{Chars: 30, Lines: 3})
		if err := w.SetMatchContext(1); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(strings.Repeat("z", 999) + "\n"))
		if !near {
			w.Write([]byte("ok\n"))
		}
		w.Write([]byte("hit\ntail\nignore\n"))
		got, err := w.FinishChecked()
		if near && (err == nil || got != "") || !near && (err != nil || got != "2- ok\n3: hit\n4- tail") {
			t.Fatal(near, got, err)
		}
	}
}

func TestMatchContextWindows(t *testing.T) {
	// Every possible hit pattern in eight source lines, including empty
	// lines, adjacent windows, long gaps and clipping at either end.
	for mask := range 256 {
		var lines []string
		for n := range 8 {
			line := ""
			if mask&(1<<n) != 0 {
				line = "hit"
			} else if n%2 == 0 {
				line = "other"
			}
			lines = append(lines, line)
		}
		raw := strings.Join(lines, "\n") + "\n"
		for _, radius := range []int{0, 1, 2, 3, 20} {
			w := Alloc("hit", Limits{Chars: 800, Lines: 8})
			if err := w.SetMatchContext(radius); err != nil {
				t.Fatal(err)
			}
			for i := range len(raw) {
				w.Write([]byte{raw[i]})
			}
			var want []string
			for i, line := range lines {
				if line == "hit" {
					want = append(want, strconv.Itoa(i+1)+": "+line)
					continue
				}
				for _, other := range lines[max(0, i-radius):min(len(lines), i+radius+1)] {
					if other == "hit" {
						want = append(want, strconv.Itoa(i+1)+"- "+line)
						break
					}
				}
			}
			if len(want) == 0 {
				want = []string{"No matching lines"}
			}
			if got, err := w.FinishChecked(); err != nil || got != strings.Join(want, "\n") {
				t.Fatalf("mask=%d radius=%d got=%q err=%v", mask, radius, got, err)
			}
		}
	}
	for _, bad := range []string{"\x00\nhit", "hit\n\xff"} {
		w := Alloc("hit", Limits{Chars: 50, Lines: 3})
		if err := w.SetMatchContext(1); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(bad))
		if text, err := w.FinishChecked(); text != "" || err == nil {
			t.Fatal("invalid context returned", text, err)
		}
	}
}
