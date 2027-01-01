package inspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"
	"tokensaver/internal/condense"
)

// SettingValues returns individually encoded JSON scalars. Never coerce
// timestamps or guess a floating point conversion for a different format.
func SettingValues(ctx context.Context, path string, data []byte, pointers []string, limits condense.Limits) ([]string, error) {
	kind := strings.ToLower(filepath.Ext(path))
	if kind == ".json" {
		values, err := SelectJSONValues(ctx, data, pointers, limits)
		if err != nil {
			return nil, err
		}
		for i, v := range values {
			if v[0] == '[' || v[0] == '{' {
				return nil, fmt.Errorf("path %d selects a collection, use json or brief", i+1)
			}
			if v[0] == '"' {
				var decoded string
				if json.Unmarshal([]byte(v), &decoded) != nil || !displayable(decoded) {
					return nil, fmt.Errorf("path %d contains unsupported text", i+1)
				}
			}
		}
		return values, nil
	}
	keys, err := manifestKeys(ctx, data, pointers)
	if err != nil {
		return nil, err
	}
	var doc *yaml.Node
	var table map[string]any
	switch kind {
	case ".yaml", ".yml":
		doc, err = yamlDocument(ctx, data)
	case ".toml":
		if toml.Unmarshal(data, &table) != nil {
			return nil, errors.New("expected valid TOML with unambiguous keys")
		}
	case ".ini":
		table, err = iniTable(ctx, string(data))
	default:
		return nil, errors.New("expected JSON, YAML, TOML or INI")
	}
	if err != nil {
		return nil, err
	}
	values := make([]string, len(keys))
	for i, parts := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var value any
		if doc != nil {
			n := doc
			for _, part := range parts {
				_, child := yamlChild(n, part)
				if child < 0 {
					return nil, missingField(i)
				}
				n = n.Content[child]
			}
			if n.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("path %d selects a collection, use brief", i+1)
			}
			switch n.ShortTag() {
			case "!!str":
				value = n.Value
			case "!!bool", "!!null", "!!int", "!!float":
				// Accept only the common JSON spelling. In particular a YAML
				// octal number must never be rendered as a decimal integer.
				if !json.Valid([]byte(n.Value)) {
					return nil, fmt.Errorf("path %d needs YAML interpretation, use brief", i+1)
				}
				values[i] = n.Value
				continue
			default:
				return nil, fmt.Errorf("path %d needs YAML interpretation, use brief", i+1)
			}
		} else {
			var ok bool
			value, ok = tableLookup(table, parts)
			if !ok {
				return nil, missingField(i)
			}
		}
		switch v := value.(type) {
		case string:
			if !displayable(v) {
				return nil, fmt.Errorf("path %d contains unsupported text", i+1)
			}
		case int64, bool:
		default:
			return nil, fmt.Errorf("path %d requires a string, boolean or integer, use brief for other types", i+1)
		}
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, err
		}
		values[i] = string(encoded)
	}
	return values, nil
}

func displayable(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, func(r rune) bool {
		return unicode.Is(unicode.Bidi_Control, r)
	})
}

// INI has multiple dialects. Read only explicit section/key assignments
// with literal string values. Reject continuations, defaults, ambiguous
// comments and case collisions even in sections outside the selection.
func iniTable(ctx context.Context, text string) (map[string]any, error) {
	root := map[string]any{}
	var fields map[string]any
	var names map[string]bool
	sections := map[string]bool{}
	line := 0
	for row := range strings.SplitSeq(text, "\n") {
		line++
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		row = strings.TrimSuffix(row, "\r")
		trimmed := strings.TrimSpace(row)
		if trimmed == "" || strings.HasPrefix(trimmed, ";") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		invalid := func() error { return fmt.Errorf("unsupported or duplicate INI entry on line %d, use read", line) }
		if strings.ContainsRune(row, '\r') || !strings.HasPrefix(row, trimmed) {
			return nil, invalid()
		}
		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(trimmed, "]") {
				return nil, invalid()
			}
			section := trimmed[1 : len(trimmed)-1]
			lower := strings.ToLower(section)
			if !iniName(section) || lower == "default" || sections[lower] {
				return nil, invalid()
			}
			fields, names = map[string]any{}, map[string]bool{}
			sections[lower], root[section] = true, fields
			continue
		}
		key, value, ok := strings.Cut(trimmed, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		lower := strings.ToLower(key)
		if fields == nil || !ok || !iniName(key) || names[lower] || strings.ContainsAny(value, ";#\"'\\%$") {
			return nil, invalid()
		}
		names[lower], fields[key] = true, value
	}
	return root, nil
}

func iniName(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-')
	})
}
