package inspect

import (
	"bytes"
	"context"
	"errors"
	"unicode/utf8"
)

// ColumnWindow is a half-open byte interval on one line, excluding CRLF.
type ColumnWindow struct{ Start, End int }

// ColumnWindows returns the union of every literal hit and the requested
// number of surrounding Unicode code points. Marking the union first keeps
// overlapping matches bounded even for a line containing millions of hits.
func ColumnWindows(ctx context.Context, line []byte, matches []string, radius, limit int) ([]ColumnWindow, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateScopeNames(matches); err != nil {
		return nil, err
	}
	if radius < 1 || radius > 1024 || len(line) > 2<<20 || !utf8.Valid(line) || bytes.ContainsAny(line, "\n\x00") {
		return nil, errors.New("expected one UTF-8 line and 1–1024 surrounding characters")
	}
	hits := make([]bool, len(line))
	for _, term := range matches {
		for pos, covered := 0, 0; pos < len(line); {
			i := bytes.Index(line[pos:], []byte(term))
			if i < 0 {
				break
			}
			start := pos + i
			end := start + len(term)
			for j := max(start, covered); j < end; j++ {
				hits[j] = true
			}
			covered = end
			pos = start + 1 // permit overlapping occurrences of this same literal
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
	}
	var spans []ColumnWindow
	for pos := 0; pos < len(line); {
		if !hits[pos] {
			pos++
			continue
		}
		start := pos
		for pos < len(line) && hits[pos] {
			pos++
		}
		end := pos
		for n := 0; n < radius && start > 0; n++ {
			_, size := utf8.DecodeLastRune(line[:start])
			start -= size
			if hits[start] {
				break
			}
		}
		for n := 0; n < radius && end < len(line); n++ {
			if hits[end] {
				break
			}
			_, size := utf8.DecodeRune(line[end:])
			end += size
		}
		if len(spans) > 0 && start <= spans[len(spans)-1].End {
			spans[len(spans)-1].End = end
		} else {
			if len(spans) >= limit {
				return nil, ErrBudget
			}
			spans = append(spans, ColumnWindow{Start: start, End: end})
		}
	}
	return spans, ctx.Err()
}
