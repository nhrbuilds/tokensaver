package inspect

import (
	"context"
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

// Test against a separate, rune-indexed implementation that expands each
// occurrence independently before translating the union back to bytes.
func TestColumnWindows(t *testing.T) {
	rng := rand.New(rand.NewSource(914))
	alphabet := []rune("aab中文✅🚀\t ")
	terms := []string{"aa", "ab", "中文", "✅", "🚀a", "a🚀"}
	for trial := 0; trial < 1500; trial++ {
		line := make([]rune, rng.Intn(128))
		for i := range line {
			line[i] = alphabet[rng.Intn(len(alphabet))]
		}
		radius := 1 + rng.Intn(9)
		selected := make([]bool, len(line))
		for i := range line {
			for _, term := range terms {
				if strings.HasPrefix(string(line[i:]), term) {
					for j := max(i-radius, 0); j < min(len(line), i+len([]rune(term))+radius); j++ {
						selected[j] = true
					}
				}
			}
		}
		var want []ColumnWindow
		for i := 0; i < len(selected); {
			if !selected[i] {
				i++
				continue
			}
			start := i
			for i < len(selected) && selected[i] {
				i++
			}
			want = append(want, ColumnWindow{len(string(line[:start])), len(string(line[:i]))})
		}
		got, err := ColumnWindows(t.Context(), []byte(string(line)), terms, radius, len(want))
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%q radius %d: got %v, %v want %v", line, radius, got, err, want)
		}
	}
}

func TestColumnWindowLimits(t *testing.T) {
	const input = "aaaaaa.....aaaa"
	matches := []string{"aaa"}
	if spans, err := ColumnWindows(t.Context(), []byte(input), matches, 1, 1); spans != nil || !errors.Is(err, ErrBudget) {
		t.Fatal(spans, err)
	}
	if spans, err := ColumnWindows(t.Context(), []byte(input), matches, 1, 2); err != nil || !slices.Equal(spans, []ColumnWindow{{0, 7}, {10, 15}}) {
		t.Fatal(spans, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := ColumnWindows(ctx, []byte(input), matches, 1, 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line, term string
		radius     int
	}{
		{"a", "a", 0}, {"a", "a", 1025}, {"a", "", 5}, {"a", "\xff", 1}, {"\xff", "a", 1}, {"a\nb", "a", 1}, {"a\x00", "a", 1},
	} {
		if _, err := ColumnWindows(t.Context(), []byte(tc.line), []string{tc.term}, tc.radius, 1); err == nil {
			t.Fatal(tc)
		}
	}
}
