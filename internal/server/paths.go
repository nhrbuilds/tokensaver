package server

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/condense"
	"tokensaver/internal/guard"
	"tokensaver/internal/recall"
)

// pathPreview runs only after guard.Hides has verified the full listing.
// End at a whole row, including the directory for every grouped filename.
// The status and recall pointer remain available even with a tiny budget.
func (r *recovery) pathPreview(l condense.Limits) string {
	total := bytes.Count(r.data, []byte{'\n'})
	id := r.pathHint[len(r.pathHint)-recall.IDLength:]
	status := func(n int) string {
		return fmt.Sprintf("exit 0; showing %d of %d paths, append --paths-after %d for the rest", n, total, n)
	}
	hint := "\n… tokensaver recall " + id
	remaining := l.Chars - utf8.RuneCountInString(status(total)+hint+guard.PathsHeader)
	shown := 0
	var rows strings.Builder
	list := r.body[len(guard.PathsHeader) : len(r.body)-len(r.pathHint)]
	for line := range bytes.SplitSeq(list, []byte{'\n'}) {
		remaining -= utf8.RuneCount(line) + 1
		if remaining < 0 || l.Lines <= 3 {
			break
		}
		l.Lines--
		shown += max(1, bytes.Count(line, []byte{' '}))
		rows.WriteByte('\n')
		rows.Write(line)
	}
	if shown == 0 {
		return status(0) + hint
	}
	return status(shown) + "\n" + strings.TrimSuffix(guard.PathsHeader, "\n") + rows.String() + hint
}

// fileError keeps the original cause for analytics while displaying the path
// as the caller supplied it, before any conversion to a root-relative path.
func fileError(path string, err error) error {
	var pe *fs.PathError
	if !errors.As(err, &pe) {
		return err
	}
	reason := ""
	switch {
	case escapesRoot(err):
		reason = "outside the project root. Use a path inside the project root"
	case errors.Is(err, fs.ErrNotExist):
		reason = "not found"
	case errors.Is(err, fs.ErrPermission):
		reason = "permission denied"
	default:
		reason = pe.Err.Error()
	}
	return fmt.Errorf("%q: %w", path, pathFailure{reason, err})
}

type pathFailure struct {
	message string
	cause   error
}

func (e pathFailure) Error() string { return e.message }
func (e pathFailure) Unwrap() error { return e.cause }

func lineCount(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}
