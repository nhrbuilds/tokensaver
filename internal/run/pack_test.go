package run

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"tokensaver/internal/analyze"
	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

func TestConsolePacking(t *testing.T) {
	var src strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&src, "building module=%03d step=%d complete\n", i, 2*i)
		if i >= 43 && i < 50 {
			fmt.Fprintf(&src, "warning: %d slow build\n", i)
		}
		if i >= 71 && i < 77 {
			fmt.Fprintf(&src, "fatal: %d could not compile\n", i)
		}
	}
	raw := src.String()
	for _, argv := range [][]string{{"external-build"}, {"ls", "-la"}} {
		o, out, _ := testOptions(t)
		o.Pack = true
		s, err := o.Replay(argv, []byte(raw), 9)
		if err != nil || !s.Stored || s.Filter != "pack" || s.Returned != int64(out.Len()) || s.Exit != 9 || !s.Failed || !strings.HasSuffix(out.String(), "tokensaver: exit 9\n") {
			t.Fatal(s, err, out)
		}
		entry, data, err := o.Store.Load(s.ID)
		if err != nil || entry.Exit != 9 || string(data) != raw {
			t.Fatal(err)
		}
		view, _, ok := strings.Cut(out.String(), "… ")
		if !ok || !guard.ExactSeries(raw, view) || strings.Count(view, "warning:") != 7 || strings.Count(view, "fatal:") != 6 {
			t.Fatal(view)
		}
	}
}

func TestConsolePackExclusions(t *testing.T) {
	raw := strings.Repeat("some repetitive test output\n", 100)
	for _, tc := range []struct {
		argv   []string
		prefix string
	}{
		{[]string{"cat"}, "password=test-credential-check\n"}, {[]string{"cat"}, "\x00\n"}, {[]string{"cat"}, "\x1b[31m\n"}, {[]string{"cat"}, "\b\n"}, {[]string{"cat"}, "\xff\n"},
		{[]string{"git", "status", "--porcelain"}, ""}, {[]string{"rg", "--count"}, ""}, {[]string{"vim"}, ""}, {[]string{"tokensaver", "run", "ls"}, ""}, {[]string{"sh", "-c", "x"}, ""},
	} {
		o, out, _ := testOptions(t)
		source := []byte(tc.prefix + raw)
		s, err := o.Replay(tc.argv, source, 0)
		if err != nil {
			t.Fatal(err)
		}
		plain := out.String()
		out.Reset()
		o.Pack = true
		got, err := o.Replay(tc.argv, source, 0)
		if err != nil || got.Filter == "pack" || strings.ReplaceAll(plain, s.ID, "") != strings.ReplaceAll(out.String(), got.ID, "") {
			t.Fatal(tc.argv, tc.prefix, got, err)
		}
	}
	for _, mode := range []string{"disabled", "pass", "cut", "no-store"} {
		o, out, _ := testOptions(t)
		o.Pack = mode != "disabled"
		o.Pass = mode == "pass"
		if mode == "no-store" {
			o.Store = recall.Store{}
		}
		capture := rawOutput{buf: *bytes.NewBufferString(raw), total: int64(len(raw)), cut: mode == "cut"}
		s := o.finish([]string{"cat"}, analyze.Plan{}, capture, "", false, Summary{})
		if out.String() != raw || s.Stored {
			t.Fatal(mode, s)
		}
	}
}

func TestConsolePackWideBlocks(t *testing.T) {
	for _, width := range []int{8, 12, 16, 17} {
		var b strings.Builder
		for i := range 64 {
			for j := range width {
				fmt.Fprintf(&b, "%c file%d in build%d ready\n", 'A'+j, i, i)
			}
		}
		view, ok := analyze.ConsoleSeries([]byte(b.String()), []byte(b.String()))
		if ok != (width <= guard.MaxSeriesWidth) || ok && !guard.ExactSeries(b.String(), view) {
			t.Fatal(width, view)
		}
	}
	if _, ok := guard.ExpandSeries("[repeat 4 × 17 lines]\n"+strings.Repeat("hello\n", 17), 1024); ok {
		t.Fatal("accepted oversized block")
	}
}
