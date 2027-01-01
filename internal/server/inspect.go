package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/analytics"
	"tokensaver/internal/cache"
	"tokensaver/internal/condense"
	"tokensaver/internal/inspect"
)

// SnapshotArgs is one snapshot op call.
type SnapshotArgs struct {
	Path  string `json:"path"`
	Since string `json:"since,omitempty"`
}

// SymbolArgs is one symbols op call.
type SymbolArgs struct {
	References bool
	Language   string `json:"language,omitempty"`
	Name       string `json:"name,omitempty"`
	Source     bool   `json:"source,omitempty"`
}

// Snapshot reads a complete file or exact line edits against a revision.
func (c Config) Snapshot(ctx context.Context, a SnapshotArgs) (string, error) {
	if a.Path == "" {
		return "", badArguments(errors.New("a file path is required"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if filepath.IsAbs(a.Path) {
		a.Path, err = filepath.Rel(c.Root, a.Path)
		if err != nil {
			return "", err
		}
	}
	var size int64
	text, err := inspect.MeasuredSnapshot(ctx, root, a.Path, a.Since, c.Store, c.Limits, &size)
	if e := analytics.CurrentEvent(ctx); e != nil && err == nil {
		e.Original += size
		e.Comparable = true
	}
	return text, err
}

// Symbols locates declarations in the root, optionally through the disk
// index.
func (c Config) Symbols(ctx context.Context, a SymbolArgs, cacheIndex bool) (string, error) {
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var store *cache.Store
	if cacheIndex {
		store = &c.Store
	}
	if a.References {
		if a.Source {
			text, err := inspect.ScopeReferences(ctx, root, a.Language, a.Name, store, c.Limits)
			if err == nil && holdsCredential(text) {
				return "", errSensitive
			}
			return text, err
		}
		return inspect.References(ctx, root, a.Language, a.Name, store, c.Limits)
	}
	return inspect.Index(ctx, root, a.Language, a.Name, a.Source, store, c.Limits)
}

// Writer builds the condenser for one response with this config's modes.
// Without an explicit Compact, Adaptive or Diagnostics request the result is
// lossless: nothing is omitted, so the caller must check Overflowed.
func (c Config) Writer(l condense.Limits, logInput bool) *condense.Writer {
	if c.Compact || c.Adaptive || c.Diagnostics {
		w := condense.Heuristic(l)
		w.Compact = c.Compact || c.Adaptive && logInput
		if c.Adaptive || c.Diagnostics {
			w.Focus = &condense.Focus{Adaptive: c.Adaptive, Log: logInput || c.Diagnostics, Context: c.Radius}
		}
		return w
	}
	return condense.Alloc("", l)
}

func isLog(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".log", ".out", ".err":
		return true
	}
	return false
}

// sourceRange returns whole source lines, including their original terminators.
// A missing endpoint or a line that cannot fit fails the entire request.
func (c Config) sourceRange(ctx context.Context, path string, start, end int) (string, error) {
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(c.Root, path)
		if err != nil {
			return "", err
		}
	}
	stat, err := root.Stat(path)
	if err != nil {
		return "", err
	}
	if !stat.Mode().IsRegular() {
		return "", badArguments(fmt.Errorf("%q is not a regular file", path))
	}
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	budgetErr := inspect.ErrBudget
	if start == end && c.columnHintAllowed(stat.Size()) {
		budgetErr = fmt.Errorf("%w. %s", inspect.ErrBudget, columnHint)
	}
	r := bufio.NewReaderSize(f, 32<<10)
	var out strings.Builder
	var data []byte
	open := false // line n has bytes from an earlier, unterminated slice
	for n := 1; n <= end; {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		b, e := r.ReadSlice('\n')
		if n >= start {
			if n-start >= c.Limits.Lines && len(b) > 0 {
				return "", budgetErr
			}
			if out.Len()+len(data)+len(b) > 4*c.Limits.Chars {
				return "", budgetErr
			}
			data = append(data, b...)
		}
		if e == bufio.ErrBufferFull {
			open = true
			continue
		}
		if e != nil && e != io.EOF {
			return "", e
		}
		if e == io.EOF && (n < end || len(data) == 0) {
			// Name the length so a caller asks for a valid range next,
			// rather than probing for the end one request at a time.
			lines := n
			if len(b) == 0 && !open {
				lines = n - 1 // the last line ended with a newline
			}
			return "", badArguments(fmt.Errorf("requested range extends past EOF: the file has %s", lineCount(lines)))
		}
		if n >= start {
			if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
				return "", errors.New("expected UTF-8 source")
			}
			out.WriteString(strconv.Itoa(n) + ": ")
			out.Write(data)
			data = data[:0]
		}
		if n == end {
			break
		}
		n++
		open = false
	}
	after, err := root.Stat(path)
	if err != nil || !os.SameFile(stat, after) || stat.Size() != after.Size() || !stat.ModTime().Equal(after.ModTime()) {
		return "", errors.New("file changed, retry")
	}
	if !fits(out.String(), c.Limits) {
		return "", budgetErr
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		e.Original += stat.Size()
		e.Comparable = true
	}
	return out.String(), nil
}

// JSON reads one or more exact subtrees from a project file.
func (c Config) JSON(ctx context.Context, path string, pointers ...string) (string, error) {
	if path == "" {
		return "", badArguments(errors.New("path is required"))
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if filepath.IsAbs(path) {
		path, err = filepath.Rel(c.Root, path)
		if err != nil {
			return "", err
		}
	}
	text, size, err := inspect.JSONValues(ctx, root, path, pointers, c.Limits)
	if e := analytics.CurrentEvent(ctx); e != nil && err == nil {
		e.Original += size
		e.Comparable = true
	}
	return text, err
}
