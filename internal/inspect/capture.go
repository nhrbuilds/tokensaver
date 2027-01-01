package inspect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	resyntax "regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Capture stores one unique whole-line match, including its source position.
// Even numeric fields stay strings so a client can distinguish 001 from 1.
type Capture struct {
	Line   int      `json:"line"`
	Values []string `json:"values"`
}

// CaptureLines scans to EOF even after every expression has matched. Any
// second matching row invalidates the lookup, even if the values agree.
func CaptureLines(ctx context.Context, data []byte, patterns []string, maxBytes int) ([]Capture, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(patterns) < 1 || len(patterns) > 8 {
		return nil, errors.New("capture requires 1–8 whole-line expressions")
	}
	if len(data) > 2<<20 || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, errors.New("capture requires UTF-8 text up to 2 MiB without NUL bytes")
	}
	compiled := make([]*regexp.Regexp, len(patterns))
	cost := 0
	for i, pattern := range patterns {
		if len(pattern) > 256 || strings.ContainsAny(pattern, "\r\n\x00") {
			return nil, fmt.Errorf("capture %d needs a single-line expression up to 256 bytes", i+1)
		}
		tree, err := resyntax.Parse(pattern, resyntax.Perl)
		if err != nil {
			return nil, fmt.Errorf("invalid capture expression %d", i+1)
		}
		cost += expressionCost(tree)
		if cost > 512 {
			return nil, errors.New("capture expressions too complex")
		}
		// The expression was parsed independently, so unmatched parentheses
		// cannot change where the whole-line anchors apply.
		re, err := regexp.Compile(`\A(?:` + pattern + `)\z`)
		if err != nil || re.NumSubexp() < 1 || re.NumSubexp() > 8 || re.MatchString("") {
			return nil, fmt.Errorf("capture %d needs 1–8 groups and must not match an empty line", i+1)
		}
		compiled[i] = re
	}
	out := make([]Capture, len(patterns))
	line := 0
	for row := range bytes.SplitAfterSeq(data, []byte{'\n'}) {
		if len(row) == 0 {
			break
		}
		line++
		if row[len(row)-1] == '\n' {
			row = bytes.TrimSuffix(row[:len(row)-1], []byte{'\r'})
		}
		for i, re := range compiled {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if len(row) == 0 {
				break
			}
			loc := re.FindSubmatchIndex(row)
			if loc == nil {
				continue
			}
			if out[i].Line != 0 {
				return nil, fmt.Errorf("capture %d matched lines %d and %d, narrow the expression", i+1, out[i].Line, line)
			}
			out[i].Line = line
			for j := 2; j < len(loc); j += 2 {
				first, last := loc[j], loc[j+1]
				if first < 0 || first == last {
					return nil, fmt.Errorf("capture %d group %d missing or empty on line %d", i+1, j/2, line)
				}
				maxBytes -= last - first
				if maxBytes < 0 {
					return nil, ErrBudget
				}
				value := string(row[first:last])
				if !displayable(value) || strings.ContainsFunc(value, unicode.IsControl) {
					return nil, fmt.Errorf("unsafe text in capture %d on line %d", i+1, line)
				}
				out[i].Values = append(out[i].Values, value)
			}
		}
	}
	for i, result := range out {
		if result.Line == 0 {
			return nil, fmt.Errorf("no matching line for capture %d", i+1)
		}
	}
	return out, nil
}
