package inspect

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// IncludeNamedJSONKeys supplements inferred pointers with top-level keys
// named separately in the task. Keep every requested path for SelectJSON to
// validate, even if another request covers its parent.
func IncludeNamedJSONKeys(ctx context.Context, raw []byte, pointers, words []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var result []string
	add := func(pointer string) error {
		if slices.Contains(result, pointer) {
			return nil
		}
		if len(result) >= 8 {
			return errors.New("select at most 8 JSON pointers per question")
		}
		result = append(result, pointer)
		return nil
	}
	for _, pointer := range pointers {
		if err := add(pointer); err != nil {
			return nil, err
		}
	}
	raw = bytes.TrimSpace(raw)
	if len(words) == 0 || len(raw) == 0 || raw[0] != '{' {
		return result, nil
	}
	names := make(map[string]bool)
	for _, word := range words {
		if word != "" {
			names[word] = true
		}
	}
	// A dotted request alone does not also select a literal dotted key.
	for _, pointer := range result {
		path := strings.TrimPrefix(pointer, "/")
		if strings.Contains(path, "/") {
			delete(names, strings.ReplaceAll(path, "/", "."))
		}
	}
	if len(names) == 0 {
		return result, nil
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if _, err := d.Token(); err != nil {
		return nil, err
	}
	var skip ignoredJSONValue
	for d.More() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		key, err := d.Token()
		if err != nil {
			return nil, err
		}
		name := key.(string)
		if names[name] {
			escaped := strings.ReplaceAll(strings.ReplaceAll(name, "~", "~0"), "/", "~1")
			if err := add("/" + escaped); err != nil {
				return nil, err
			}
			delete(names, name)
			if len(names) == 0 {
				break
			}
		}
		if err := d.Decode(&skip); err != nil {
			return nil, err
		}
	}
	return result, ctx.Err()
}

// Let the decoder skip a complete value without copying or decoding its contents.
type ignoredJSONValue struct{}

func (*ignoredJSONValue) UnmarshalJSON([]byte) error { return nil }
