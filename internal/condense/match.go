package condense

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrMatchLineBudget distinguishes a single oversized hit from many hits.
// Narrowing a literal on the same line cannot make that line fit.
var ErrMatchLineBudget = errors.New("one matching line exceeds output budget, increase the character limit")

// literalMatches retains the requested lines and one unfinished line across
// writes. Match the original bytes so stripping never changes source positions.
type literalMatches struct {
	partial              []byte
	out                  strings.Builder
	number, lines, chars int
	err                  error
	before               []contextLine
	lastShown, through   int
}

type contextLine struct {
	data     []byte
	oversize bool
}

// SetMatchContext enables exact surrounding lines on a fresh literal writer.
// Overlapping windows share source lines. No context is sampled or clipped.
func (w *Writer) SetMatchContext(radius int) error {
	if radius < 0 || radius > 20 || w.Original != 0 || w.Match == "" || !w.lossless {
		return errors.New("context requires a literal match and a radius from 0 to 20")
	}
	w.matches.before = make([]contextLine, radius)
	return nil
}

func (m *literalMatches) write(p []byte, literal string, limits Limits) {
	// Most chunks of a large log have no hits. Count those source lines
	// in bulk, excluding both seams where a literal could span writes.
	if len(m.before) == 0 && m.err == nil && len(p) <= LosslessCeiling {
		if len(m.partial) > 0 {
			if i := bytes.IndexByte(p, '\n'); i >= 0 {
				m.line(p[:i], literal, limits)
				p = p[i+1:]
			}
		}
		if end := bytes.LastIndexByte(p, '\n') + 1; end > 0 && !bytes.Contains(p[:end], []byte(literal)) {
			m.number += bytes.Count(p[:end], []byte{'\n'})
			p = p[end:]
		}
	}
	for len(p) > 0 && m.err == nil {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			if len(m.partial)+len(p) > LosslessCeiling {
				m.err = ErrLosslessCeiling
				return
			}
			m.partial = append(m.partial, p...)
			return
		}
		m.line(p[:i], literal, limits)
		p = p[i+1:]
	}
}

func (m *literalMatches) line(line []byte, literal string, limits Limits) {
	m.number++
	if len(m.partial)+len(line) > LosslessCeiling {
		m.err = ErrLosslessCeiling
		return
	}
	if len(m.partial) > 0 {
		line = append(m.partial, line...)
		m.partial = m.partial[:0]
	}
	hit := bytes.Contains(line, []byte(literal))
	radius := len(m.before)
	if hit {
		for n := max(m.lastShown+1, m.number-radius); n < m.number; n++ {
			prev := m.before[n%radius]
			if prev.oversize {
				m.err = errors.New("surrounding lines exceed output budget")
				return
			}
			m.emit(n, prev.data, "- ", limits)
			if m.err != nil {
				return
			}
		}
		m.emit(m.number, line, ": ", limits)
		m.through = m.number + radius
	} else if m.number <= m.through {
		m.emit(m.number, line, "- ", limits)
	} else if radius > 0 {
		// Retain only unmatched lines that a later hit can still request.
		prev := &m.before[m.number%radius]
		prev.oversize = limits.Chars > 0 && len(line) > 4*limits.Chars
		if !prev.oversize {
			prev.data = append(prev.data[:0], line...)
		}
	}
}

func (m *literalMatches) emit(n int, line []byte, separator string, limits Limits) {
	if len(m.before) > 0 && (!utf8.Valid(line) || bytes.IndexByte(line, 0) >= 0) {
		m.err = errors.New("match context requires UTF-8 text")
		return
	}
	m.lastShown = n
	prefix := strconv.Itoa(n) + separator
	if m.lines > 0 {
		m.chars++
	}
	m.lines++
	size := len(prefix) + utf8.RuneCount(line)
	if separator == ": " && limits.Chars > 0 && size > limits.Chars {
		m.err = ErrMatchLineBudget
		return
	}
	m.chars += size
	if (limits.Chars > 0 && m.chars > limits.Chars) || (limits.Lines > 0 && m.lines > limits.Lines) {
		m.err = errors.New("matching lines exceed output budget, narrow the match or increase limits")
		return
	}
	if m.out.Len()+len(prefix)+len(line)+min(m.lines-1, 1) > LosslessCeiling {
		m.err = ErrLosslessCeiling
		return
	}
	if m.lines > 1 {
		m.out.WriteByte('\n')
	}
	m.out.WriteString(prefix)
	m.out.Write(line)
}

func (m *literalMatches) finish(literal string, limits Limits) (string, error) {
	if m.err == nil && len(m.partial) > 0 {
		m.line(nil, literal, limits)
	}
	if m.err != nil {
		return "", m.err
	}
	if m.lines == 0 {
		return "No matching lines", nil
	}
	return m.out.String(), nil
}
