package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestPackText(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "計測 count=%d value=%04d left=%d\r\n", i, 7*i, 300-2*i)
		if i == 74 {
			b.WriteString("ERROR different result 51\r\n")
		}
	}
	for _, tail := range []string{"", "\n", "\n\n", "done"} {
		raw := b.String() + tail
		got, err := PackText(raw, "", 0)
		if err != nil || !strings.Contains(got, "step -2") || !strings.Contains(got, "different result 51") || len(got) > len(raw)/3 {
			t.Fatal(got, err)
		}
		if s, err := UnpackText(got); err != nil || s != raw {
			t.Fatal(s, err)
		}
		for _, bad := range []string{got + "\n", got[:len(got)-1], strings.Replace(got, "result 51", "result 52", 1), strings.Replace(got, "step +7", "step +8", 1), strings.Replace(got, "v1", "v2", 1), packPrefix + "v1 9999999999 x]\na"} {
			if s, err := UnpackText(bad); err == nil || s != "" {
				t.Fatal("accepted damaged stream", s)
			}
		}
		if _, err = PackText(got, "", 0); err == nil {
			t.Fatal("nested pack")
		}
	}
	for _, s := range []string{"", "small\n", strings.Repeat("[repeat literal\n", 100), strings.Repeat("⟨1..9⟩\n", 100), strings.Repeat("\x1b[0mtext\n", 100)} {
		if got, err := PackText(s, "", 0); got != s || err != nil {
			t.Fatal(got, err)
		}
		if got, err := UnpackText(s); got != s || err != nil {
			t.Fatal(got, err)
		}
	}
}

func TestSteppedReports(t *testing.T) {
	var lint, cc, logs strings.Builder
	lint.WriteString("/tmp/report.js\n")
	for i := range 80 {
		fmt.Fprintf(&lint, "  %d:5  error  'key%d' is not defined  no-undef\n", i*2+1, i)
		fmt.Fprintf(&cc, "unit.c:%d:4: warning: variable 'unused_%d' [-Wunused]\n", 100-i, i)
		fmt.Fprintf(&logs, "INFO amount=%d job=%d\n", i*17, i)
		if i == 40 {
			lint.WriteString("  81:8  warning  bad arg  sample-rule\n")
			cc.WriteString("unit.c:60:2: error: bad arg\n")
			logs.WriteString("WARN bad arg\n")
		}
	}
	lint.WriteString("\n✖ 81 problems (80 errors, 1 warning)\n")
	for _, tc := range []struct{ raw, view string }{
		{lint.String(), reduceEslint([]byte(lint.String())).Text},
		{cc.String(), reduceCC([]byte(cc.String())).Text},
	} {
		if !strings.Contains(tc.view, "bad arg") || !strings.Contains(tc.view, " step ") || !guard.ExactSeries(tc.raw, tc.view) || guard.Hides([]byte(tc.raw), []byte(tc.view)) {
			t.Fatal(tc.view)
		}
		if !guard.Hides([]byte(tc.raw), []byte(strings.Replace(tc.view, "bad arg", "other arg", 1))) {
			t.Fatal("lost diagnostic")
		}
	}
	view, ok := FoldLog(logs.String())
	if !ok || !strings.Contains(view, "step +17") || !strings.Contains(view, "WARN bad arg") || !guard.ExactSeries(logs.String(), view+"\n") {
		t.Fatal(view)
	}
}

func FuzzPackText(f *testing.F) {
	f.Add(sampleRows(14))
	f.Add(strings.Repeat("foo and bar\n", 200))
	f.Add("x\n\n[repeat 1 × 1 lines]\n")
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 32768 {
			return
		}
		p, err := PackText(s, "", 0)
		if err != nil {
			if !strings.HasPrefix(s, packPrefix) {
				t.Fatal(err)
			}
			return
		}
		q, err := UnpackText(p)
		if err != nil || s != q || len(p) > len(s) {
			t.Fatal("bad round trip", err)
		}
	})
}

func TestPackAround(t *testing.T) {
	var b strings.Builder
	for i := range 220 {
		fmt.Fprintf(&b, "INFO job=%03d total=%d\n", i, 17*i)
	}
	for _, term := range []string{"job=000", "job=10", "job=219"} {
		got, err := PackText(b.String(), term, 2)
		if err != nil || len(got) > len(b.String())/2 {
			t.Fatal(err, got)
		}
		if restored, err := UnpackText(got); restored != b.String() || err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(b.String(), "\n")
		for i, line := range lines {
			if strings.Contains(line, term) {
				for _, want := range lines[max(i-2, 0):min(i+3, 220)] {
					if strings.Count(got, want+"\n") != 1 {
						t.Fatal(want, got)
					}
				}
			}
		}
	}
	for _, s := range []string{"absent", "\x00", "a\nb", "\xff", strings.Repeat("x", 513), ""} {
		if _, err := PackText(b.String(), s, 1); err == nil {
			t.Fatal(s)
		}
	}
}

func BenchmarkPackIrregular(b *testing.B) {
	var raw strings.Builder
	for i := range 99998 {
		fmt.Fprintf(&raw, "INFO worker %03d duration=%06dms on user %09d completed step %d\n", i%31, int64(i)*int64(i)%22327, i, i*37%99)
	}
	input := raw.String()
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	for b.Loop() {
		got, err := PackText(input, "", 0)
		if err != nil || got != input {
			b.Fatal("unexpected irregular reduction")
		}
	}
}

func TestPackedColumnsAndLiterals(t *testing.T) {
	raw := strings.Repeat("checking the spool directory\n", 100) + sampleRows(120)
	rows := strings.Split(strings.TrimSuffix(raw, "\n"), "\n")
	terms := []string{rows[100], rows[129], rows[130], rows[len(rows)-1]}
	packed, err := PackKeeping(raw, terms, 2)
	if err != nil || !strings.HasPrefix(packed, packPrefix+"v2 ") || !strings.Contains(packed, "[repeat ") || !strings.Contains(packed, "[rows ") {
		t.Fatal(err, packed)
	}
	if restored, err := UnpackText(packed); err != nil || restored != raw {
		t.Fatal(err, "mixed round trip")
	}
	for _, i := range []int{100, 129, 130, len(rows) - 1} {
		for _, line := range rows[max(100, i-2):min(len(rows), i+3)] {
			if strings.Count(packed, line+"\n") != 1 {
				t.Error("missing or duplicated", line)
			}
		}
	}
	for _, bad := range []string{
		strings.Replace(packed, "v2", "v3", 1), strings.Replace(packed, "v2", "v1", 1),
		strings.Replace(packed, "⟨1⟩", "⟨2⟩", 1), strings.Replace(packed, "⟨2⟩", "⟨9⟩", 1),
		strings.Replace(packed, "[rows ", "[rows 999999", 1), packed[:len(packed)-1],
	} {
		if got, err := UnpackText(bad); err == nil || got != "" {
			t.Error("accepted damaged mixed pack")
		}
	}
	for _, bad := range [][]string{{"checking", "no-such-entry"}, {"checking", ""}, make([]string, 9)} {
		if b, err := PackKeeping(raw, bad, 0); err == nil || b != "" {
			t.Error("ignored missing or invalid literal")
		}
	}
	// Legacy markers are literal text in v1, even if they look like tables.
	literal := "[rows 6, substitute columns left to right]\n"
	raw = literal + strings.Repeat("old record\n", 80)
	v1 := packHeader(raw, "v1") + "\n" + literal + "[repeat 80 × 1 lines]\nold record\n"
	if decoded, err := UnpackText(v1); err != nil || decoded != raw {
		t.Error("legacy marker", err)
	}
}

func TestPackedWideBlock(t *testing.T) {
	var b strings.Builder
	for i := range 40 {
		for j := range 15 {
			fmt.Fprintf(&b, "building subtask %c for request %03d\n", 'A'+j, i)
		}
	}
	packed, err := PackKeeping(b.String(), nil, 0)
	if err != nil || !strings.Contains(packed, "× 15 lines") {
		t.Fatal(err, packed)
	}
	if raw, err := UnpackText(packed); err != nil || raw != b.String() {
		t.Fatal(err)
	}
}
