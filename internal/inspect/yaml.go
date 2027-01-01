package inspect

import (
	"bytes"
	"context"
	"errors"
	"io"

	"go.yaml.in/yaml/v3"
)

// Work on the syntax tree without resolving aliases, interpreting tags or
// decoding scalar values. Reject constructs that require context elsewhere.
func validateYAML(ctx context.Context, n *yaml.Node, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 64 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return errors.New("YAML paths require at most 64 levels, without anchors, aliases or explicit tags")
	}
	if n.Kind == yaml.MappingNode {
		seen := make(map[string]bool, len(n.Content)/2)
		for i := 0; i < len(n.Content); i += 2 {
			key := n.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || seen[key.Value] {
				return errors.New("YAML paths require unique string keys without merges")
			}
			seen[key.Value] = true
		}
	}
	for _, child := range n.Content {
		if err := validateYAML(ctx, child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// A block item's node can start below its dash or explicit key marker.
// Use the parent indentation to avoid attaching that marker to a prior value.
func yamlItemLine(data []byte, start []int, parent, item *yaml.Node) int {
	if item.Line <= 0 || item.Line >= len(start) || parent.Column <= 0 {
		return 0
	}
	if item.Column == parent.Column && parent.Kind == yaml.MappingNode {
		return item.Line
	}
	marker := byte('?')
	if parent.Kind == yaml.SequenceNode {
		marker = '-'
	}
	for line := item.Line; line >= parent.Line && line > 0; line-- {
		row := data[start[line-1]:start[line]]
		col := parent.Column - 1
		if len(row) > col && row[col] == marker && (len(row) == col+1 || bytes.IndexByte([]byte(" \t\r\n"), row[col+1]) >= 0) {
			return line
		}
		if line < item.Line {
			rest := bytes.TrimSpace(row)
			if len(rest) > 0 && rest[0] != '#' {
				break
			}
		}
	}
	return item.Line
}

func yamlDocument(ctx context.Context, data []byte) (*yaml.Node, error) {
	// Only LF and CRLF agree with the line positions used for excerpts.
	if bytes.Count(data, []byte("\r")) != bytes.Count(data, []byte("\r\n")) || bytes.ContainsAny(data, "\u0085\u2028\u2029") {
		return nil, errors.New("YAML paths require LF or CRLF line endings")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc, extra yaml.Node
	if decoder.Decode(&doc) != nil || len(doc.Content) != 1 || decoder.Decode(&extra) != io.EOF {
		return nil, errors.New("expected a single valid YAML document")
	}
	if err := validateYAML(ctx, &doc, 0); err != nil {
		return nil, err
	}
	return doc.Content[0], nil
}

// A mapping's key and value occupy adjacent slots. Sequence indices
// point directly to the selected element.
func yamlChild(n *yaml.Node, key string) (int, int) {
	switch n.Kind {
	case yaml.SequenceNode:
		if pos, ok := manifestIndex(key, len(n.Content)); ok {
			return pos, pos
		}
	case yaml.MappingNode:
		for k := 0; k < len(n.Content); k += 2 {
			if n.Content[k].Value == key {
				return k, k + 1
			}
		}
	}
	return -1, -1
}

func yamlRanges(ctx context.Context, data []byte, start []int, paths [][]string) ([][]SourceRange, error) {
	root, err := yamlDocument(ctx, data)
	if err != nil {
		return nil, err
	}
	out := make([][]SourceRange, len(paths))
	for i, keys := range paths {
		n := root
		first, last := 1, len(start)-1
		flow := false
		for _, key := range keys {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			flow = flow || n.Style&yaml.FlowStyle != 0
			index, child := yamlChild(n, key)
			if index < 0 {
				return nil, missingField(i)
			}
			// The enclosing entry is indivisible for a flow mapping or
			// sequence. Still validate every remaining key and index.
			if !flow {
				first = yamlItemLine(data, start, n, n.Content[index])
				if child+1 < len(n.Content) {
					last = yamlItemLine(data, start, n, n.Content[child+1]) - 1
				}
			}
			n = n.Content[child]
		}
		if first < 1 || last < first || last >= len(start) || n.Line < first || n.Line > last {
			return nil, errors.New("ambiguous YAML source range")
		}
		out[i] = []SourceRange{{Start: start[first-1], End: start[last], First: first, Last: last}}
	}
	return out, nil
}
