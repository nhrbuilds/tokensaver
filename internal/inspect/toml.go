package inspect

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

// Verify path existence against TOML semantics independently of the syntax
// walk below. In particular, selecting an inline table must not let a missing
// child look like a successful lookup.
func tableLookup(value any, keys []string) (any, bool) {
	for _, key := range keys {
		switch curr := value.(type) {
		case map[string]any:
			next, ok := curr[key]
			if !ok {
				return nil, false
			}
			value = next
		case []any:
			i, ok := manifestIndex(key, len(curr))
			if !ok {
				return nil, false
			}
			value = curr[i]
		default:
			return nil, false
		}
	}
	return value, true
}

// A nested header under [[workers]] belongs to its most recently opened
// element. Identify each array by its first slot in the immutable decoded tree.
func tomlTable(root map[string]any, keys []string, array bool, opened map[*any]int) ([]string, bool) {
	var path []string
	for i, key := range keys {
		path = append(path, key)
		value := root[key]
		if list, ok := value.([]any); ok {
			if len(list) == 0 {
				return nil, false
			}
			slot := &list[0]
			if array && i == len(keys)-1 {
				opened[slot]++
			}
			index := opened[slot] - 1
			if index < 0 || index >= len(list) {
				return nil, false
			}
			path = append(path, strconv.Itoa(index))
			value = list[index]
		}
		var ok bool
		root, ok = value.(map[string]any)
		if !ok {
			return nil, false
		}
	}
	return path, true
}

func tomlRanges(ctx context.Context, data []byte, start []int, paths [][]string) ([][]SourceRange, error) {
	var root map[string]any
	if toml.Unmarshal(data, &root) != nil {
		return nil, errors.New("expected valid TOML with unambiguous keys")
	}
	for i, keys := range paths {
		if _, ok := tableLookup(root, keys); !ok {
			return nil, missingField(i)
		}
	}
	var parser unstable.Parser
	parser.Reset(data)
	out := make([][]SourceRange, len(paths))
	var current []string
	opened := make(map[*any]int)
	invalid := errors.New("cannot locate TOML source unambiguously")
	for parser.NextExpression() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := parser.Expression()
		it := n.Key()
		var keys []string
		var offset int
		for it.Next() {
			key := it.Node()
			if len(keys) == 0 {
				offset = int(key.Raw.Offset)
			}
			keys = append(keys, string(key.Data))
			if len(keys) > 64 {
				return nil, invalid
			}
		}
		if len(keys) == 0 {
			return nil, invalid
		}
		last := offset
		var full []string
		switch n.Kind {
		case unstable.Table, unstable.ArrayTable:
			var ok bool
			current, ok = tomlTable(root, keys, n.Kind == unstable.ArrayTable, opened)
			if !ok {
				return nil, invalid
			}
			full = current
		case unstable.KeyValue:
			full = slices.Concat(current, keys)
			last = int(n.Raw.Offset) + int(n.Raw.Length) - 1
		default:
			return nil, invalid
		}
		if last < offset || last >= len(data) {
			return nil, invalid
		}
		for i, want := range paths {
			size := min(len(full), len(want))
			if !slices.Equal(full[:size], want[:size]) {
				continue
			}
			// Include the enclosing table header or assignment for a
			// nested path, and all descendants of a selected table.
			first, _ := slices.BinarySearch(start, offset+1)
			end, _ := slices.BinarySearch(start, last+1)
			spans := out[i]
			if len(spans) > 0 && spans[len(spans)-1].Last+1 == first {
				spans[len(spans)-1].Last = end
				spans[len(spans)-1].End = start[end]
			} else {
				out[i] = append(spans, SourceRange{Start: start[first-1], End: start[end], First: first, Last: end})
			}
		}
	}
	if parser.Error() != nil {
		return nil, invalid
	}
	for _, spans := range out {
		if len(spans) == 0 {
			return nil, invalid
		}
	}
	return out, nil
}
