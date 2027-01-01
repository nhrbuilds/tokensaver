// Package inspect provides complete, budget-checked views of local source files.
package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/condense"
)

// ReadSource reads a bounded, stable version. Always re-open the source before using any index.
func ReadSource(ctx context.Context, root *os.Root, path string) ([]byte, error) {
	const maxSize = 2 << 20
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q is not a regular file", path)
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	before, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > maxSize {
		return nil, fmt.Errorf("%q must be a regular file up to 2 MiB", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	after, err := root.Stat(path)
	if err != nil {
		return nil, err
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() || int64(len(data)) != before.Size() {
		return nil, fmt.Errorf("%q changed during read, retry", path)
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fmt.Errorf("%q is not UTF-8 text", path)
	}
	return data, ctx.Err()
}

var ErrBudget = errors.New("complete result exceeds output budget; narrow the request or increase --max-lines and --max-chars")

func fits(s string, l condense.Limits) bool {
	return utf8.RuneCountInString(s) <= l.Chars && strings.Count(strings.TrimSuffix(s, "\n"), "\n")+1 <= l.Lines
}
