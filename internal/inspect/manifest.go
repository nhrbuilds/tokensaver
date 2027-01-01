package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ManifestRanges validates the complete document before returning original
// source lines for each pointer. Inline values keep the surrounding statement.
func ManifestRanges(ctx context.Context, path string, data []byte, pointers []string) ([][]SourceRange, error) {
	keys, err := manifestKeys(ctx, data, pointers)
	if err != nil {
		return nil, err
	}
	// start contains a sentinel for the end of the last physical line.
	start := []int{0}
	for i, b := range data {
		if b == '\n' {
			start = append(start, i+1)
		}
	}
	if start[len(start)-1] != len(data) {
		start = append(start, len(data))
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return yamlRanges(ctx, data, start, keys)
	case ".toml":
		return tomlRanges(ctx, data, start, keys)
	default:
		return nil, errors.New("expected YAML or TOML")
	}
}

func manifestKeys(ctx context.Context, data []byte, pointers []string) ([][]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > 512<<10 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 || len(pointers) < 1 || len(pointers) > 8 {
		return nil, errors.New("expected 1–8 paths in a UTF-8 manifest up to 512 KiB")
	}
	var tree jsonPath
	keys := make([][]string, len(pointers))
	for i, pointer := range pointers {
		if _, err := tree.add(pointer); err != nil {
			return nil, fmt.Errorf("path %d: %w", i+1, err)
		}
		for part := range strings.SplitSeq(pointer[1:], "/") {
			keys[i] = append(keys[i], decodePointerKey(part))
		}
	}
	return keys, nil
}

func manifestIndex(key string, size int) (int, bool) {
	i, err := strconv.Atoi(key)
	return i, err == nil && i >= 0 && i < size && strconv.Itoa(i) == key
}

func missingField(index int) error {
	return fmt.Errorf("manifest path %d not found, check the key or zero-based index", index+1)
}
