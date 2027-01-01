package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func sampleRows(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "worker shard-%03d: action %x finished processing item %d in reporting service (region south)\n", 17*i%29, 31*i+157, i*i)
		if i == 13 {
			b.WriteString("warning: unexpected branch\nfatal: index missing\n")
		}
	}
	return b.String()
}

func TestColumnView(t *testing.T) {
	src := sampleRows(48)
	raw := []byte(src)
	view, ok := ConsoleSeries(raw, raw)
	if !ok || !strings.Contains(view, "[rows ") || !strings.Contains(view, "warning: unexpected branch\nfatal: index missing\n") || !guard.ExactRows(src, view) {
		t.Fatal(view)
	}
	for _, pair := range [][2]string{{"⟨1⟩", "⟨2⟩"}, {"⟨2⟩", "⟨3⟩"}, {"⟨3⟩", "⟨4⟩"}, {"000 9d 0", "000 9d 1"}, {"000 9d 0", "000 9d"}, {"000 9d 0", "000 9d 0 1"}, {"[rows 14", "[rows 1234567890"}, {"[rows 14", "[rows 15"}, {"region south", "region north"}} {
		altered := strings.Replace(view, pair[0], pair[1], 1)
		if guard.ExactRows(src, altered) {
			t.Fatal("accepted mutation", pair)
		}
	}
	for _, s := range []string{"[rows 3,\n" + src, "⟨1⟩\n" + src, strings.TrimSpace(src), src + "\x1b\n"} {
		if _, ok := ConsoleSeries([]byte(s), raw); ok {
			t.Fatal("accepted conflicting or incomplete text")
		}
	}
	if _, ok := ConsoleSeries(raw, []byte(strings.Repeat("item\n", 120))); ok {
		t.Fatal("replaced shorter output")
	}
}

func FuzzConsoleSeries(f *testing.F) {
	f.Add("normal complete item", "nothing", uint8(9))
	f.Add("worker shard-", " settled", uint8(3))
	f.Add("fatal failure", " unexpected", uint8(1))
	f.Fuzz(func(t *testing.T, prefix, suffix string, step uint8) {
		if len(prefix)+len(suffix) > 512 {
			return
		}
		var b strings.Builder
		for i := range 24 {
			fmt.Fprintf(&b, "%s %d in a moderately long row of status information %s %d\n", prefix, i*int(step), suffix, (i*i)%(int(step)+1))
		}
		raw := b.String()
		if view, ok := ConsoleSeries([]byte(raw), []byte(raw)); ok {
			if len(view) >= len(raw) || !(guard.ExactRows(raw, view) || guard.ExactSeries(raw, view) || guard.ExactCycles(raw, view)) {
				t.Fatal("lost bytes")
			}
		}
	})
}

func TestConsoleMixedRows(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("dispatching new request\n", 90))
	diagnostics := strings.Repeat("warning: delayed reply\n", 8)
	b.WriteString(diagnostics)
	for i := range 96 {
		fmt.Fprintf(&b, "uploads/report%05d.csv\n", i*i+31)
	}
	src := b.String()
	view, ok := ConsoleSeries([]byte(src), []byte(src))
	if !ok || !guard.ExactRows(src, view) || !strings.Contains(view, "[repeat ") ||
		!strings.Contains(view, diagnostics) || !strings.Contains(view, "uploads/⟨1⟩.csv\nreport00031\nreport00032\n") {
		t.Fatal(view)
	}
	if guard.ExactRows(src, strings.Replace(view, "report00031", "report0031", 1)) {
		t.Fatal("accepted lost padding")
	}
}

func TestShortRowsRequireSavings(t *testing.T) {
	src := "prefix-AAAAA\nprefix-BBBBB\nprefix-CCCCC\nprefix-DDDDD\nprefix-EEEEE\nprefix-FFFFF\n"
	raw := strings.Repeat("copying work queue\n", 90) + src
	view, ok := ConsoleSeries([]byte(raw), []byte(raw))
	if !ok || !strings.HasSuffix(view, src) || !guard.ExactSeries(raw, view) {
		t.Fatal("charged a table to an unrelated run", view)
	}
}
