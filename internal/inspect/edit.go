package inspect

import (
	"bytes"
	"context"
	"fmt"
	"slices"

	ts "github.com/odvcencio/gotreesitter"
)

// FunctionSelection retains a short read-only preamble before the first
// indexed declaration. It never widens the selected line ranges.
type FunctionSelection struct {
	Functions []Symbol
	Header    string
}

// EditableFunctions selects parsed functions on their original whole lines.
// A line shared with other code cannot be authorized by a function name.
func EditableFunctions(ctx context.Context, path string, data []byte, names []string) (*FunctionSelection, error) {
	lang := languageOf(path)
	if lang == "" {
		return nil, fmt.Errorf("unsupported source file %q", path)
	}
	list, err := parseSource(ctx, path, lang, data, syntax{editing: true})
	if err != nil {
		return nil, err
	}
	starts := []int{0}
	for line := range bytes.SplitAfterSeq(data, []byte("\n")) {
		if len(line) != 0 {
			starts = append(starts, starts[len(starts)-1]+len(line))
		}
	}
	var found []Symbol
	first := len(starts)
	for _, s := range list {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		first = min(first, s.First)
		if (s.Kind != "func" && s.Kind != "component") || !slices.Contains(names, s.Name) {
			continue
		}
		if s.First < 1 || s.Last < s.First || s.Last >= len(starts) || s.Start < starts[s.First-1] ||
			s.Start >= starts[s.First] || s.End <= s.Start || s.End <= starts[s.Last-1] || s.End > starts[s.Last] {
			return nil, fmt.Errorf("invalid function boundaries for %q", s.Name)
		}
		before := bytes.TrimSpace(data[starts[s.First-1]:s.Start])
		after := bytes.TrimSpace(data[s.End:starts[s.Last]])
		if s.Shared || len(before) > 0 || len(after) > 0 && !bytes.Equal(after, []byte(";")) {
			return nil, fmt.Errorf("%q shares a boundary line with other text in %q", s.Name, path)
		}
		found = append(found, s)
	}
	slices.SortFunc(found, func(a, b Symbol) int { return a.First - b.First })
	for i := 1; i < len(found); i++ {
		if found[i].First <= found[i-1].Last {
			return nil, fmt.Errorf("overlapping selected functions in %q", path)
		}
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("no selected function in %q", path)
	}
	result := &FunctionSelection{Functions: found}
	if first > 1 && first <= 25 && starts[first-1] <= 1024 {
		header := data[:starts[first-1]]
		if len(bytes.TrimSpace(header)) > 0 {
			result.Header = string(header)
		}
	}
	return result, nil
}

// Python blocks can include comment-only lines after the last statement.
// Follow the syntax tree so a '#' inside a multiline string stays editable.
func (s *syntax) pythonEditEnd(end *ts.Node) *ts.Node {
	last := end
	for last.ChildCount() > 0 {
		var next *ts.Node
		for i := last.ChildCount() - 1; i >= 0; i-- {
			child := last.Child(i)
			if s.kind(child) != "comment" && child.EndByte() > child.StartByte() {
				next = child
				break
			}
		}
		if next == nil {
			break
		}
		last = next
	}
	if last.EndPoint().Row < end.EndPoint().Row {
		return last
	}
	return end
}
