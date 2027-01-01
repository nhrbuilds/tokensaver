package inspect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/condense"
	"tokensaver/internal/guard"
)

// JSONValue retains the single-pointer interface and its exact source spelling.
func JSONValue(ctx context.Context, root *os.Root, path, pointer string, limits condense.Limits) (string, int64, error) {
	return JSONValues(ctx, root, path, []string{pointer}, limits)
}

// JSONValues reads and accounts for the source once, regardless of field count.
func JSONValues(ctx context.Context, root *os.Root, path string, pointers []string, limits condense.Limits) (string, int64, error) {
	data, err := ReadSource(ctx, root, path)
	if err != nil {
		return "", 0, err
	}
	result, err := SelectJSON(ctx, data, pointers, limits)
	if err != nil {
		return "", 0, err
	}
	return result, int64(len(data)), nil
}

// SelectJSON preserves a single value verbatim. Multiple values form
// an array in request order, retaining each value's original bytes.
func SelectJSON(ctx context.Context, data []byte, pointers []string, limits condense.Limits) (string, error) {
	values, err := SelectJSONValues(ctx, data, pointers, limits)
	if err != nil {
		return "", err
	}
	if len(values) == 1 {
		return values[0], nil
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, value := range values {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(value)
		if b.Len() > 4*limits.Chars {
			return "", ErrBudget
		}
	}
	b.WriteByte(']')
	if !fits(b.String(), limits) {
		return "", ErrBudget
	}
	return b.String(), nil
}

// A single decoder walks shared prefixes once. Each node points back into
// the validated input, including when both a parent and a child are requested.
type jsonPath struct {
	children map[string]*jsonPath
	raw      []byte
	selected bool
}

func decodePointerKey(part string) string {
	return strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
}

func (p *jsonPath) add(pointer string) (*jsonPath, error) {
	if !strings.HasPrefix(pointer, "/") || len(pointer) > 2048 || strings.Count(pointer, "/") > 64 {
		return nil, errors.New("expected a JSON pointer starting with / (up to 64 segments and 2048 bytes)")
	}
	if !utf8.ValidString(pointer) || strings.Contains(pointer, "�") {
		return nil, errors.New("ambiguous replacement character in pointer")
	}
	for part := range strings.SplitSeq(pointer[1:], "/") {
		for i := 0; i < len(part); i++ {
			if part[i] != '~' {
				continue
			}
			i++
			if i == len(part) || (part[i] != '0' && part[i] != '1') {
				return nil, errors.New("invalid JSON pointer escape")
			}
		}
		key := decodePointerKey(part)
		if p.children == nil {
			p.children = make(map[string]*jsonPath)
		}
		if p.children[key] == nil {
			p.children[key] = &jsonPath{}
		}
		p = p.children[key]
	}
	if p.selected {
		return nil, errors.New("duplicate JSON pointer")
	}
	p.selected = true
	return p, nil
}

// SelectJSONValues returns individually bounded excerpts for reuse across
// questions. No excerpts are released if any selector fails.
func SelectJSONValues(ctx context.Context, data []byte, pointers []string, limits condense.Limits) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(pointers) < 1 || len(pointers) > 8 {
		return nil, errors.New("select 1 to 8 JSON pointers")
	}
	var root jsonPath
	nodes := make([]*jsonPath, len(pointers))
	for i, pointer := range pointers {
		node, err := root.add(pointer)
		if err != nil {
			return nil, fmt.Errorf("pointer %d: %w", i+1, err)
		}
		nodes[i] = node
	}
	if !guard.ValidJSON(data) {
		return nil, errors.New("invalid JSON document")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := root.walk(ctx, d, data, true); err != nil {
		return nil, err
	}
	values := make([]string, len(nodes))
	for i, node := range nodes {
		if node.raw == nil {
			return nil, fmt.Errorf("JSON pointer not found: %q", pointers[i])
		}
		if len(node.raw) > 4*limits.Chars || !fits(string(node.raw), limits) {
			return nil, ErrBudget
		}
		values[i] = string(node.raw)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func (p *jsonPath) walk(ctx context.Context, d *json.Decoder, data []byte, topLevel bool) error {
	open, err := d.Token()
	if err != nil {
		return err
	}
	if open != json.Delim('{') && open != json.Delim('[') {
		return errors.New("cannot descend through JSON scalar")
	}
	// Convert only requested indices. Rendering every index in a large
	// array would allocate a string per element.
	var indices map[int]*jsonPath
	if open == json.Delim('[') {
		indices = make(map[int]*jsonPath, len(p.children))
		for key, child := range p.children {
			if i, err := strconv.Atoi(key); err == nil && i >= 0 && strconv.Itoa(i) == key {
				indices[i] = child
			}
		}
	}
	var skip ignoredJSONValue
	remaining := len(indices)
	for i := 0; d.More(); i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var child *jsonPath
		if open == json.Delim('{') {
			token, err := d.Token()
			if err != nil {
				return err
			}
			child = p.children[token.(string)]
		} else {
			child = indices[i]
		}
		if child == nil {
			if err := d.Decode(&skip); err != nil {
				return err
			}
			continue
		}
		// Equivalent escaped keys count as duplicates in an object.
		if child.raw != nil {
			return errors.New("ambiguous duplicate JSON key")
		}
		start := d.InputOffset()
		if len(child.children) != 0 {
			if err := child.walk(ctx, d, data, false); err != nil {
				return err
			}
		} else if err := d.Decode(&skip); err != nil {
			return err
		}
		// InputOffset can precede the colon or comma. JSON syntax has
		// already been verified, so only separators and whitespace can lead.
		child.raw = bytes.TrimLeft(data[start:d.InputOffset()], " \t\n\r:,")
		// A validated root array has no repeated indices or enclosing keys
		// to check. Nested arrays must leave the decoder at their closing
		// delimiter so the parent can still detect duplicate keys.
		if topLevel && indices != nil {
			remaining--
			if remaining == 0 {
				return nil
			}
		}
	}
	_, err = d.Token()
	return err
}
