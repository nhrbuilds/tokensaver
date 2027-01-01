package inspect

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// VisitMatches visits each matching line once, in source-walk order. The
// visitor receives one-based line numbers and zero-based term indices.
// The line and indices are borrowed and valid only until the visitor returns.
func VisitMatches(ctx context.Context, root *os.Root, dir, language string, includeDeps bool, terms []string, visit func(string, int, []byte, []int) error) error {
	if err := validateScopeNames(terms); err != nil {
		return err
	}
	if dir == "" {
		dir = "."
	}
	if dir != "." {
		if !fs.ValidPath(dir) || strings.ContainsAny(dir, ":\\") || !filepath.IsLocal(dir) || strings.Count(dir, "/") >= 64 {
			return errors.New("expected an indexed project-relative directory")
		}
		prefix := ""
		for part := range strings.SplitSeq(dir, "/") {
			if skipSourceDir(part, includeDeps) {
				return errors.New("directory excluded from the source index")
			}
			prefix += part
			info, err := root.Lstat(filepath.FromSlash(prefix))
			if err != nil {
				return err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("expected a directory without symlinks")
			}
			prefix += "/"
		}
	}
	return walkSourceAt(ctx, root, dir, language, includeDeps, func(path, _ string, data []byte) error {
		if !utf8.ValidString(path) {
			return errors.New("invalid UTF-8 source path")
		}
		// Most files do not contain any of the requested terms.
		var candidates, ids [8]int
		active := candidates[:0]
		for i, term := range terms {
			if bytes.Contains(data, []byte(term)) {
				active = append(active, i)
			}
		}
		if len(active) == 0 {
			return nil
		}
		n := 0
		for row := range bytes.Lines(data) {
			n++
			if err := ctx.Err(); err != nil {
				return err
			}
			if row[len(row)-1] == '\n' {
				row = bytes.TrimSuffix(row[:len(row)-1], []byte{'\r'})
			}
			matched := ids[:0]
			for _, i := range active {
				if bytes.Contains(row, []byte(terms[i])) {
					matched = append(matched, i)
				}
			}
			if len(matched) > 0 {
				if err := visit(path, n, row, matched); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
