package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tokensaver/internal/analytics"
	"tokensaver/internal/inspect"
)

// SelectChanges operates only on a saved patch. No Git execution and no
// reads of the working files named by the patch.
func (c Config) SelectChanges(ctx context.Context, path string, names []string, match string) (string, error) {
	if !inspect.DiffPath(path) || c.Limits.Strip {
		return "", errors.New("choose one .diff or .patch without noise stripping")
	}
	root, err := os.OpenRoot(c.Root)
	if err != nil {
		return "", err
	}
	defer root.Close()
	local := path
	if filepath.IsAbs(path) {
		local, err = filepath.Rel(c.Root, path)
		if err != nil {
			return "", err
		}
	}
	data, err := inspect.ReadSource(ctx, root, local)
	if err != nil {
		return "", err
	}
	changes, err := inspect.DiffFiles(ctx, data, names)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%q\n", path)
	for _, change := range changes {
		if holdsCredential(string(data[change.Start:change.End])) {
			return "", errSensitive
		}
		spans := []inspect.SourceRange{change}
		if match != "" {
			var kept, total int
			spans, kept, total, err = inspect.DiffHunks(ctx, data, change, match)
			if err != nil {
				return "", err
			}
			fmt.Fprintf(&b, "%d/%d hunks matching %q\n", kept, total, match)
		}
		for _, span := range spans {
			if b.Len()+span.End-span.Start > 4*c.Limits.Chars {
				return "", inspect.ErrBudget
			}
			fmt.Fprintf(&b, "L%d-%d\n", span.First, span.Last)
			b.Write(data[span.Start:span.End])
		}
	}
	if !fits(b.String(), c.Limits) {
		return "", inspect.ErrBudget
	}
	if holdsCredential(b.String()) {
		return "", errSensitive
	}
	if e := analytics.CurrentEvent(ctx); e != nil {
		// A local path-specific diff might be equally small.
		e.Original = int64(b.Len())
		e.Comparable = true
	}
	return b.String(), ctx.Err()
}
