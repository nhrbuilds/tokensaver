package analytics

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Lifetime is the global estimate for the history still on this machine.
type Lifetime struct {
	Label   string
	Compact string
}

type lifetimeDay struct {
	info   os.FileInfo
	totals Totals
}

type lifetimeCache map[string]*lifetimeDay

// Use the same calendar and event validation as the dashboard. Keep only
// daily aggregates, never the event stream. Cleared files drop out on refresh.
func (days lifetimeCache) read(dir string, now time.Time) Lifetime {
	next := make(lifetimeCache)
	var total Totals
	var failed bool
	today := now.Format(time.DateOnly)
	skipped, err := ReadDays(dir, func(day time.Time) func(Event) {
		date := day.Format(time.DateOnly)
		if date > today {
			return nil
		}
		info, err := os.Lstat(filepath.Join(dir, date+".jsonl"))
		if err != nil || !info.Mode().IsRegular() {
			failed = true
			return nil
		}
		old := days[date]
		if old != nil && os.SameFile(old.info, info) && old.info.Size() == info.Size() && old.info.ModTime().Equal(info.ModTime()) {
			next[date] = old
			return nil
		}
		entry := &lifetimeDay{info: info}
		next[date] = entry
		return entry.totals.Add
	})
	if failed || err != nil {
		return Lifetime{Label: "Lifetime savings unavailable"}
	}
	clear(days)
	for date, d := range next {
		if skipped == 0 {
			days[date] = d
		}
		if d.totals.Compared > 0 {
			total.Add(Event{Comparable: true, Original: d.totals.Original, Returned: d.totals.Returned})
		}
	}
	if total.Compared == 0 {
		return Lifetime{Label: "Lifetime · No comparable calls"}
	}
	n := total.Tokens
	verb := "saved"
	if n < 0 {
		verb = "extra"
		n = -n
	}
	compact := compactTokens(n)
	label := "Lifetime · ~" + compact + " tokens " + verb
	if skipped > 0 {
		return Lifetime{Label: label + " (partial)"}
	}
	if total.Tokens < 0 {
		compact = "+" + compact
	}
	return Lifetime{Label: label, Compact: "~" + compact}
}

// Round before choosing the suffix so 999,950 is 1M instead of 1000K.
func compactTokens(n int64) string {
	for _, unit := range []struct {
		size   int64
		suffix string
	}{{1e12, "T"}, {1e9, "B"}, {1e6, "M"}, {1e3, "K"}} {
		if n >= unit.size-unit.size/20000 {
			tenths := (n + unit.size/20) / (unit.size / 10)
			return strings.TrimSuffix(fmt.Sprintf("%d.%d", tenths/10, tenths%10), ".0") + unit.suffix
		}
	}
	return fmt.Sprint(n)
}

// WatchLifetime runs off the UI thread and publishes only changed estimates.
func WatchLifetime(ctx context.Context, update func(Lifetime)) {
	dir, err := Directory()
	if err != nil {
		update(Lifetime{Label: "Lifetime savings unavailable"})
		return
	}
	days := make(lifetimeCache)
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	var last Lifetime
	for ctx.Err() == nil {
		value := days.read(dir, time.Now())
		if value != last && ctx.Err() == nil {
			update(value)
			last = value
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// LifetimeReader returns the lifetime estimate on request. It keeps the
// per-day aggregates between calls so unchanged files are not reread.
type LifetimeReader struct {
	mu   sync.Mutex
	days lifetimeCache
}

func (l *LifetimeReader) Read(now time.Time) Lifetime {
	dir, err := Directory()
	if err != nil {
		return Lifetime{Label: "Lifetime savings unavailable"}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.days == nil {
		l.days = make(lifetimeCache)
	}
	return l.days.read(dir, now)
}
