package analyze

import (
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/guard"
)

func TestExactSeries(t *testing.T) {
	var rows []string
	for i := 1; i <= 32; i++ {
		rows = append(rows, fmt.Sprintf("file.c:%d:2: error: #error option_%02d", i, i), "   | ^~~~~")
		if i == 12 {
			rows = append(rows, "extra detail: changed type")
		}
	}
	got, ok := compactSeries(rows, 6)
	view := strings.Join(got, "\n")
	raw := []byte(strings.Join(rows, "\n"))
	if !ok || !strings.Contains(view, "⟨01..12⟩") || !strings.Contains(view, "⟨13..32⟩") || guard.Hides(raw, []byte(view)) {
		t.Fatal(view)
	}
	for _, part := range []string{"⟨01..12⟩", "extra detail: changed type", "⟨13..32⟩", "12 ×", "   | ^~~~~"} {
		if !guard.Hides(raw, []byte(strings.Replace(view, part, "?", 1))) {
			t.Fatalf("missed mutation to %q", part)
		}
	}
	for _, line := range []string{"x", "already ⟨1..2⟩", "@@ hunk header @@"} {
		if _, ok := compactSeries([]string{line, line, line, line}, 1); ok {
			t.Fatal(line)
		}
	}
}

func TestSeriesIrregular(t *testing.T) {
	var b strings.Builder
	for i := range 100 {
		fmt.Fprintf(&b, "var n%d=%d;", i, i+1)
	}
	if s, ok := compactFragments("+" + b.String()); !ok || !strings.Contains(s, "⟨1..100⟩") {
		t.Fatal(s)
	}
	if _, ok := compactFragments("-" + strings.Replace(b.String(), "n72=", "n73=", 1)); ok {
		t.Fatal("silently regularized an irregular edit")
	}
	header := "diff --git a/yarn.lock b/yarn.lock\n--- a/yarn.lock\n+++ b/yarn.lock\n@@ -0,0 +1,41 @@\n"
	rows := strings.Repeat("+package-v1.2.3\n", 20)
	got := reduceGitDiff([]byte(header + rows + "+billing-v9\n" + rows))
	if !got.Cut || !strings.Contains(got.Text, "+billing-v9") {
		t.Fatal(got)
	}
}

func TestLogSeriesKeepsWarnings(t *testing.T) {
	var b strings.Builder
	b.WriteString(strings.Repeat("INFO preparing worker process\n", 50))
	for i := range 20 {
		fmt.Fprintf(&b, "WARN request_id=%d status=429\n", i)
	}
	view, ok := FoldLog(b.String())
	if !ok || strings.Count(view, "WARN request_id=") != 20 {
		t.Fatal(view)
	}
}

func TestVerifiedSeries(t *testing.T) {
	for _, ending := range []string{"", "\n", "\n\n"} {
		var raw strings.Builder
		for i := range 100 {
			fmt.Fprintf(&raw, "start %04d\r\nrow=%d\r\n", i, i+9)
			if i == 40 {
				raw.WriteString("unusual line\n")
			}
		}
		raw.WriteString(strings.Repeat("WARN low disk space\n", 9))
		raw.WriteString(strings.Repeat("FAIL invalid input\n", 9))
		raw.WriteString("done" + ending)
		view, ok := VerifiedSeries(raw.String())
		if !ok || !guard.ExactSeries(raw.String(), view) || strings.Count(view, "WARN") != 9 || strings.Count(view, "FAIL") != 9 || !strings.Contains(view, "unusual line") {
			t.Fatal(view)
		}
		if guard.ExactSeries(raw.String(), strings.Replace(view, "unusual line", "changed", 1)) {
			t.Fatal("accepted changed evidence")
		}
		for _, prefix := range []string{"[repeat 4 × 1 lines]\n", "⟨0..41⟩\n"} {
			if got, changed := VerifiedSeries(prefix + raw.String()); changed || got != prefix+raw.String() {
				t.Error("rewrote an existing marker")
			}
		}
	}
}
