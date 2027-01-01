package inspect

import (
	"slices"
	"strings"
)

// shortChanges finds a shortest insertion/deletion script for small edits,
// including shifts in runs of repeated lines. Myers' frontier only needs
// 2*d+1 diagonals. Stop at 64 steps and keep the linear diff for large edits.
func shortChanges(old, now []digest, lines []string) []Edit {
	const limit = 64
	if len(old) > len(now)+limit || len(now) > len(old)+limit {
		return nil
	}
	const center = limit + 1
	type frontier [2*limit + 3]int
	trace := make([]frontier, 0, limit+1)
	var v frontier
	// A diagonal k contains points (x,y) for which x-y=k.
	previous := func(v *frontier, d, k int) int {
		if k == -d || (k != d && v[center+k-1] < v[center+k+1]) {
			return k + 1
		}
		return k - 1
	}
	for d := 0; d <= limit; d++ {
		for k := -d; k <= d; k += 2 {
			p := previous(&v, d, k)
			x := v[center+p]
			if p < k {
				x++
			}
			y := x - k
			for x < len(old) && y < len(now) && old[x] == now[y] {
				x++
				y++
			}
			v[center+k] = x
			if x != len(old) || y != len(now) {
				continue
			}
			// Backtrack one edit at a time. Consecutive steps without a
			// matching line between them form one replacement.
			var edits []Edit
			var insertStart, insertEnd int
			for distance := d; distance > 0; distance-- {
				prev := &trace[distance-1]
				p := previous(prev, distance, k)
				a := prev[center+p]
				b := a - p
				del, ins := 0, 1
				if p < k {
					del, ins = 1, 0
				}
				if len(edits) == 0 || edits[len(edits)-1].At != a+1+del {
					if n := len(edits); n > 0 {
						edits[n-1].Insert = strings.Join(lines[insertStart:insertEnd], "")
					}
					insertEnd = b + ins
					edits = append(edits, Edit{})
				}
				change := &edits[len(edits)-1]
				change.At = a + 1
				change.Delete += del
				insertStart = b
				k = p
			}
			if n := len(edits); n > 0 {
				edits[n-1].Insert = strings.Join(lines[insertStart:insertEnd], "")
			}
			slices.Reverse(edits)
			return edits
		}
		trace = append(trace, v)
	}
	return nil
}

// Check every retained digest and inserted byte in order before using a
// candidate. Cached line hashes are never a source of replacement text.
func exactChanges(old, now []digest, lines []string, edits []Edit) bool {
	a, b := 0, 0
	for _, e := range edits {
		start := e.At - 1
		keep := start - a
		if keep < 0 || start > len(old) || e.Delete < 0 || e.Delete > len(old)-start || keep > len(now)-b || !slices.Equal(old[a:start], now[b:b+keep]) {
			return false
		}
		a, b = start+e.Delete, b+keep
		for text := e.Insert; text != ""; {
			if b >= len(lines) || !strings.HasPrefix(text, lines[b]) {
				return false
			}
			text = text[len(lines[b]):]
			b++
		}
	}
	return slices.Equal(old[a:], now[b:])
}
