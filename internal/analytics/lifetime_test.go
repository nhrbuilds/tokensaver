package analytics

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLifetimeEstimate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "history")
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	cache := make(lifetimeCache)
	check := func(label, compact string) {
		t.Helper()
		if got := cache.read(dir, now); got != (Lifetime{label, compact}) {
			t.Fatalf("unexpected lifetime %+v", got)
		}
	}
	record := func(offset int, original, returned int64, comparable bool) {
		t.Helper()
		if err := Append(dir, now.AddDate(0, 0, offset), Event{Project: "0123456789abcdef", Tool: "read", Original: original, Returned: returned, Comparable: comparable}); err != nil {
			t.Fatal(err)
		}
	}
	check("Lifetime · No comparable calls", "")
	record(1, 5000, 0, true)
	record(0, 40000, 1, false)
	check("Lifetime · No comparable calls", "")
	record(-1, 4002, 0, true)
	record(0, 2, 0, true)
	check("Lifetime · ~1K tokens saved", "~1K")
	first := cache["2026-12-30"]
	record(0, 0, 4012, true)
	check("Lifetime · ~2 tokens extra", "~+2")
	if first == nil || cache["2026-12-30"] != first {
		t.Fatal("unchanged history was rescanned")
	}
	if err := os.Remove(filepath.Join(dir, "2026-12-31.jsonl")); err != nil {
		t.Fatal(err)
	}
	check("Lifetime · ~1K tokens saved", "~1K")
}

func TestCompactTokens(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1K", 2450: "2.5K", 999949: "999.9K", 999950: "1M", 1000000: "1M", 1600000000: "1.6B"} {
		if got := compactTokens(n); got != want {
			t.Errorf("%d: got %s, want %s", n, got, want)
		}
	}
}
