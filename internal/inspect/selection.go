package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	resyntax "regexp/syntax"
	"slices"
	"strings"
	"unicode/utf8"

	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

var warningLine = lazyre.New(`(?i)\b(warn(ing)?|critical|alert|emergency|retry|timeout|timed out|exception|error|failed|panic|fatal)\b`)

// LineSpan is a one-based inclusive interval of original source lines.
type LineSpan struct{ First, Last int }

// Selection combines explicit intervals with literal hits on one snapshot.
// Scope uses the index for enclosing declarations. Otherwise Context is the
// number of surrounding lines to keep for each literal.
type Selection struct {
	RequireMatches bool   // fail before rendering if any requested literal is absent
	Columns        int    // optional horizontal context for rendering selected lines
	Duplicates     bool   // select repeated nonblank lines and diagnostics within this file
	Exclude        string // whole-line Go regexp, positive selectors always win
	Ranges         []LineSpan
	Matches        []string
	Scope          bool
	Context        int
}

// Select returns disjoint byte ranges and one-based indexes of unmatched
// literals. It never silently clips an explicit endpoint at EOF.
func (s Selection) Select(ctx context.Context, path string, data []byte, maxLines int) ([]SourceRange, []int, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(data) > 2<<20 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, nil, errors.New("selection requires UTF-8 text up to 2 MiB without NUL bytes")
	}
	selectors := len(s.Matches) + len(s.Ranges)
	if s.Duplicates && (s.Scope || s.Exclude != "" || selectors != 0) {
		return nil, nil, errors.New("duplicate selection accepts only context")
	}
	if (!s.Duplicates && s.Exclude == "" && selectors == 0) || selectors > 16 || s.Context < 0 || s.Context > 20 ||
		s.Context != 0 && (s.Scope || !s.Duplicates && len(s.Matches) == 0) {
		return nil, nil, errors.New("expected ranges or matches, with either scope or 0–20 surrounding lines")
	}
	var exclude *regexp.Regexp
	if s.Exclude != "" {
		if s.Scope || len(s.Exclude) > 256 || !utf8.ValidString(s.Exclude) || strings.ContainsAny(s.Exclude, "\r\n\x00") {
			return nil, nil, errors.New("exclude requires a single-line Go regexp up to 256 bytes without scope")
		}
		// Validate before anchoring. Unmatched parentheses must never
		// escape the group and turn a full-line match into a substring.
		tree, err := resyntax.Parse(s.Exclude, resyntax.Perl)
		if err != nil || expressionCost(tree) > 512 {
			return nil, nil, errors.New("invalid or too complex exclusion expression")
		}
		exclude, err = regexp.Compile(`\A(?:` + tree.String() + `)\z`)
		if err != nil || exclude.MatchString("") {
			return nil, nil, errors.New("invalid exclude expression or matches an empty line")
		}
	}
	if len(s.Matches) > 0 {
		if err := validateScopeNames(s.Matches); err != nil {
			return nil, nil, err
		}
	}
	n := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	// One byte per source line, even with many overlapping hits. Build byte
	// offsets only for the windows that the caller can actually receive.
	chosen := make([]bool, n)
	total := 0
	include := func(first, last int) error {
		if first < 1 || last < first || last > n {
			return fmt.Errorf("requested lines %d-%d outside file with %d lines", first, last, n)
		}
		for i := first - 1; i < last; i++ {
			if !chosen[i] {
				chosen[i] = true
				total++
				if total > maxLines {
					return ErrBudget
				}
			}
		}
		return nil
	}
	for _, span := range s.Ranges {
		if err := include(span.First, span.Last); err != nil {
			return nil, nil, err
		}
	}
	var missing []int
	var literals [][]byte
	for i, name := range s.Matches {
		if bytes.Contains(data, []byte(name)) {
			literals = append(literals, []byte(name))
		} else {
			missing = append(missing, i+1)
		}
	}
	if (exclude != nil || s.RequireMatches) && len(missing) != 0 {
		return nil, nil, fmt.Errorf("no match for required literal %v", missing)
	}
	if s.Scope && len(s.Matches) > 0 {
		var windows []SourceRange
		var err error
		if DiffPath(path) {
			windows, err = diffRanges(ctx, data, nil, s.Matches)
		} else {
			windows, err = ScopeRanges(ctx, path, s.Matches, data)
		}
		if err != nil {
			return nil, nil, err
		}
		for _, r := range windows {
			if err := include(r.First, r.Last); err != nil {
				return nil, nil, err
			}
		}
	} else if s.Duplicates {
		if err := selectDuplicates(ctx, data, n, s.Context, include); err != nil {
			return nil, nil, err
		}
	} else if len(literals) > 0 || exclude != nil {
		row := 0
		for line := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			if len(line) == 0 {
				break
			} // SplitAfterSeq includes an empty suffix after the final LF.
			row++
			if exclude != nil {
				// Preserve original terminators in the output. Only strip
				// the line ending for matching the anchored expression.
				value := line
				if value[len(value)-1] == '\n' {
					value = bytes.TrimSuffix(value[:len(value)-1], []byte{'\r'})
				}
				if !exclude.Match(value) || guard.HasDiagnostic(value) || warningLine.Match(value) {
					if err := include(row, row); err != nil {
						return nil, nil, err
					}
				}
			}
			if slices.ContainsFunc(literals, func(needle []byte) bool { return bytes.Contains(line, needle) }) {
				if err := include(max(1, row-s.Context), min(n, row+s.Context)); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	var out []SourceRange
	row, offset := 0, 0
	for line := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
		if total == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if chosen[row] {
			if row == 0 || !chosen[row-1] {
				out = append(out, SourceRange{First: row + 1, Start: offset})
			}
			r := &out[len(out)-1]
			r.Last = row + 1
			r.End = offset + len(line)
			total--
		}
		row++
		offset += len(line)
	}
	return out, missing, ctx.Err()
}

// Bound counted repetition before the regexp compiler expands it. Nested
// repeats with a short spelling can otherwise build very large programs.
func expressionCost(expr *resyntax.Regexp) int {
	cost := 1 + len(expr.Rune)
	for _, sub := range expr.Sub {
		cost += expressionCost(sub)
		if cost > 512 {
			return 513
		}
	}
	if expr.Op == resyntax.OpRepeat {
		cost *= max(expr.Min+1, expr.Max)
	}
	return min(cost, 513)
}

func selectDuplicates(ctx context.Context, data []byte, n, radius int, include func(int, int) error) error {
	// Index only the first occurrence. A negative value marks a group
	// whose first occurrence is already included. Keep original bytes
	// for the ranges, ignoring only line terminators when comparing.
	first := make(map[string]int)
	window := func(row int) error {
		return include(max(1, row-radius), min(n, row+radius))
	}
	row := 0
	for line := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if len(line) == 0 {
			break
		}
		row++
		if line[len(line)-1] == '\n' {
			line = bytes.TrimSuffix(line[:len(line)-1], []byte{'\r'})
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if guard.HasDiagnostic(line) || warningLine.Match(line) {
			if err := window(row); err != nil {
				return err
			}
			continue
		}
		prev := first[string(line)]
		if prev == 0 {
			if len(first) >= 100000 {
				return errors.New("duplicate selection exceeds 100000 distinct entries")
			}
			first[string(line)] = row
			continue
		}
		if prev > 0 {
			if err := window(prev); err != nil {
				return err
			}
			first[string(line)] = -prev
		}
		if err := window(row); err != nil {
			return err
		}
	}
	return nil
}
