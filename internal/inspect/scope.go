package inspect

import (
	"bytes"
	"cmp"
	"container/heap"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
)

// ScopeRanges selects the smallest indexed function or component containing
// each literal occurrence. Unscoped hits retain two lines on either side.
// The union is in source order. No matches return nil without an error.
func ScopeRanges(ctx context.Context, path string, names []string, data []byte) ([]SourceRange, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lang := languageOf(path)
	if lang == "" {
		return nil, fmt.Errorf("unsupported source file %q", path)
	}
	if err := validateScopeNames(names); err != nil {
		return nil, err
	}
	if len(data) > 2<<20 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("scope requires UTF-8 source up to 2 MiB without NUL bytes")
	}
	return fileScopes(ctx, path, lang, names, data, nil)
}

// ScopeReferences reports all matching windows across indexed source. A
// failed read, parse or budget check invalidates the complete result.
func ScopeReferences(ctx context.Context, root *os.Root, language, name string, store *cache.Store, limits condense.Limits) (string, error) {
	return ScopeReferencesFor(ctx, root, language, []string{name}, store, limits)
}

// ScopeReferencesFor merges overlapping matches across questions. Every
// requested literal must occur in at least one file in the indexed scope.
func ScopeReferencesFor(ctx context.Context, root *os.Root, language string, names []string, store *cache.Store, limits condense.Limits) (string, error) {
	if err := validateScopeNames(names); err != nil {
		return "", err
	}
	var out referenceOutput
	found := make([]bool, len(names))
	err := walkSource(ctx, root, language, func(path, lang string, data []byte) error {
		ranges, err := fileScopes(ctx, path, lang, names, data, store)
		if err != nil {
			return fmt.Errorf("%q: %w", path, err)
		}
		if len(ranges) > 0 && len(names) > 1 {
			for i, name := range names {
				if !found[i] {
					found[i] = bytes.Contains(data, []byte(name))
				}
			}
		}
		for _, r := range ranges {
			body := bytes.TrimSuffix(data[r.Start:r.End], []byte("\n"))
			if err := out.add(fmt.Sprintf("%q:%d-%d\n%s", path, r.First, r.Last, body), limits); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(names) > 1 {
		if i := slices.Index(found, false); i >= 0 {
			return "", fmt.Errorf("literal %d has no match in the indexed source scope", i+1)
		}
	}
	return out.finish(limits)
}

func validateScopeNames(names []string) error {
	if len(names) < 1 || len(names) > 8 {
		return errors.New("scope requires 1–8 distinct literals")
	}
	for i, name := range names {
		if len(name) > 512 || !utf8.ValidString(name) || strings.TrimSpace(name) == "" || strings.ContainsAny(name, "\r\n\x00") {
			return errors.New("scope requires nonblank single-line UTF-8 literals of 1–512 bytes")
		}
		if slices.Contains(names[:i], name) {
			return errors.New("scope requires distinct literals")
		}
	}
	return nil
}

func fileScopes(ctx context.Context, path, lang string, names []string, data []byte, store *cache.Store) ([]SourceRange, error) {
	if !slices.ContainsFunc(names, func(name string) bool { return bytes.Contains(data, []byte(name)) }) {
		return nil, ctx.Err()
	}
	list, err := symbols(ctx, path, lang, data, store)
	if err != nil {
		return nil, err
	}
	return scopeRanges(ctx, names, data, list)
}

// A fixed-width literal makes both ends of the search interval advance
// monotonically. Each scope enters and leaves the heap at most once per
// literal, even on one very long line with many nested declarations.
type activeScopes []Symbol

func (h activeScopes) Len() int           { return len(h) }
func (h activeScopes) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h activeScopes) Less(i, j int) bool { return h[i].End-h[i].Start < h[j].End-h[j].Start }
func (h *activeScopes) Push(x any)        { *h = append(*h, x.(Symbol)) }
func (h *activeScopes) Pop() any {
	i := len(*h) - 1
	sym := (*h)[i]
	*h = (*h)[:i]
	return sym
}

func scopeRanges(ctx context.Context, names []string, data []byte, list []Symbol) ([]SourceRange, error) {
	starts := make([]int, 1, bytes.Count(data, []byte("\n"))+2)
	for line := range bytes.SplitAfterSeq(data, []byte("\n")) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(line) > 0 {
			starts = append(starts, starts[len(starts)-1]+len(line))
		}
	}
	n := len(starts) - 1
	var scopes []Symbol
	for _, s := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if s.Kind != "func" && s.Kind != "component" {
			continue
		}
		if s.First < 1 || s.Last < s.First || s.Last > n || s.Start >= s.End ||
			s.Start < starts[s.First-1] || s.Start >= starts[s.First] ||
			s.End <= starts[s.Last-1] || s.End > starts[s.Last] {
			return nil, errors.New("invalid enclosing declaration range")
		}
		scopes = append(scopes, s)
	}
	slices.SortFunc(scopes, func(a, b Symbol) int { return cmp.Compare(a.Start, b.Start) })

	// Store the furthest selected line for each start. Nested matches can
	// select an earlier start than a preceding match, even on the same line.
	through := make([]int, n+1)
	var active activeScopes
	for _, name := range names {
		remaining := scopes
		active = active[:0]
		needle := []byte(name)
		for row := 1; row <= n; row++ {
			for at := starts[row-1]; at < starts[row]; {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				i := bytes.Index(data[at:starts[row]], needle)
				if i < 0 {
					break
				}
				at += i
				for len(remaining) > 0 && remaining[0].Start <= at {
					if remaining[0].End >= at+len(needle) {
						heap.Push(&active, remaining[0])
					}
					remaining = remaining[1:]
				}
				for len(active) > 0 && active[0].End < at+len(needle) {
					heap.Pop(&active)
				}
				first, last := max(1, row-2), min(n, row+2)
				// The same window covers subsequent hits on this line until
				// a declaration starts or the current one stops covering the
				// full literal. The latter can happen on an overlapping hit.
				next := starts[row]
				if len(active) > 0 {
					first, last = active[0].First, active[0].Last
					next = min(next, active[0].End-len(needle)+1)
				}
				if len(remaining) > 0 {
					next = min(next, remaining[0].Start)
				}
				through[first] = max(through[first], last)
				at = next
			}
		}
	}
	var ranges []SourceRange
	for first, last := range through {
		if last == 0 {
			continue
		}
		if len(ranges) > 0 && ranges[len(ranges)-1].Last+1 >= first {
			prev := &ranges[len(ranges)-1]
			prev.Last = max(prev.Last, last)
			prev.End = starts[prev.Last]
		} else {
			ranges = append(ranges, SourceRange{starts[first-1], starts[last], first, last})
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return ranges, nil
}
