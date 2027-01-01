package condense

import (
	"fmt"
	"strings"
	"testing"
)

func TestProgress(t *testing.T) {
	input := strings.Join([]string{
		"=== RUN   TestCart/case001",
		"=== RUN   TestCart/case002",
		"    cart.go:4: got 3 want 2",
		"=== RUN   TestCart/case003",
		"    --- PASS: TestCart/case001 (0.01s)",
		"    --- FAIL: TestCart/case002 (0.01s)",
		"    --- PASS: TestCart/case003 (0.01s)",
		"    --- PASS: TestCart/case004 (0.01s)",
		"    --- PASS: TestCart/case005 (0.02s)",
		"    --- PASS: TestCart/case007 (0.02s)",
		"    --- PASS: TestCart/case08 (0.02s)",
		"    --- PASS: TestCart/case08 (0.02s)",
		"    --- SKIP: TestCart/case09 (0.02s)",
		"FAIL",
	}, "\n")
	want := strings.Replace(input, "case001\n=== RUN   TestCart/case002", "case[001..002]", 1)
	want = strings.Replace(want, "case003 (0.01s)\n    --- PASS: TestCart/case004", "case[003..004]", 1)
	for _, step := range []int{1, 7, len(input)} {
		w := Heuristic(Limits{8000, 12, false})
		w.Compact = true
		for i := 0; i < len(input); i += step {
			w.Write([]byte(input[i:min(i+step, len(input))]))
		}
		if got := w.Finish(); got != want {
			t.Fatalf("chunk %d: %q", step, got)
		}
	}
}

func TestProgressFallback(t *testing.T) {
	input := "=== RUN   Test001\n=== RUN   Test002\n" + strings.Repeat("noise\n", 60) + "panic: root cause\n" + strings.Repeat("noise\n", 60)
	for _, l := range []Limits{{500, 10, false}, {45, 200, false}, {50, 5, true}} {
		for _, match := range []string{"", "Test", "root cause"} {
			a, b := Heuristic(l), Heuristic(l)
			a.Match, b.Match, b.Compact = match, match, true
			a.Write([]byte(input))
			b.Write([]byte(input))
			if got, want := b.Finish(), a.Finish(); got != want {
				t.Fatalf("got %q want %q", got, want)
			}
		}
	}
}

func TestProgressLastLine(t *testing.T) {
	w := Heuristic(Limits{100, 2, false})
	w.Compact = true
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(w, "=== RUN   TestA/%04d\n", i)
	}
	if got := w.Finish(); got != "=== RUN   TestA/[0001..5000]" {
		t.Fatal(got)
	}
}

func TestExactProgressGroups(t *testing.T) {
	const src = "=== RUN   TestX/01\r\n=== RUN   TestX/02\r\nwarning\n\n--- PASS: Foo01 (0.01s)\n--- PASS: Foo02 (0.02s)\n--- FAIL: Foo03\n\t原因\n"
	const want = "=== RUN   TestX/[01..02]\r\nwarning\n\n--- PASS: Foo01 (0.01s)\n--- PASS: Foo02 (0.02s)\n--- FAIL: Foo03\n\t原因\n"
	limits := Limits{Chars: 500, Lines: 20}
	got, grouped := GroupTestProgress(src, limits)
	if !grouped || got != want {
		t.Fatalf("lost evidence %q", got)
	}
	for _, input := range []string{"", "unmarked\n", src + "[01..02]", "=== RUN   Item1\n=== RUN   Item03"} {
		if out, used := GroupTestProgress(input, limits); used || out != input {
			t.Fatalf("unexpected grouping %q", out)
		}
	}
	if out, used := GroupTestProgress(src, Limits{Chars: 40, Lines: 2}); used || out != src {
		t.Fatal("budget must not cause clipping")
	}
}
