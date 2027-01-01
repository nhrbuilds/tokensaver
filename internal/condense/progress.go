package condense

import (
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
	"unicode/utf8"
)

// Compact only runs of consecutively numbered Go test progress records.
// A different name, digit width, indentation, duration or status breaks a run.
var progressLine = lazyre.New(`^(=== RUN +|[ \t]*--- PASS: )([^ \t]*?)([0-9]{1,18})( \([0-9]+(\.[0-9]+)?s\))?\r?$`)

type progress struct {
	output                      strings.Builder
	chars, lines                int
	prefix, first, last, suffix string
	next                        uint64
	used, overflow              bool
}

func (p *progress) emit(s string, l Limits) {
	if p.lines > 0 {
		p.output.WriteByte('\n')
		p.chars++
	}
	p.chars += utf8.RuneCountInString(s)
	p.lines++
	if p.lines > l.Lines || p.chars > l.Chars {
		p.overflow = true
		p.output.Reset()
		return
	}
	p.output.WriteString(s)
}

func (p *progress) flush(l Limits) {
	if p.first == "" || p.overflow {
		return
	}
	id := p.first
	if p.first != p.last {
		id = "[" + p.first + ".." + p.last + "]"
		p.used = true
	}
	p.emit(p.prefix+id+p.suffix, l)
	p.first = ""
}

func (p *progress) add(s string, l Limits) {
	if p.overflow {
		return
	}
	idx := progressLine.FindStringSubmatchIndex(s)
	if idx == nil {
		p.flush(l)
		if !p.overflow {
			p.emit(s, l)
		}
		return
	}
	start, end := idx[6], idx[7]
	prefix, digits, suffix := s[:start], s[start:end], s[end:]
	number, _ := strconv.ParseUint(digits, 10, 64) // at most 18 decimal digits
	if p.first == "" || prefix != p.prefix || suffix != p.suffix || len(digits) != len(p.first) || number != p.next {
		p.flush(l)
		if p.overflow {
			return
		}
		p.prefix, p.first, p.suffix = prefix, digits, suffix
	}
	p.last, p.next = digits, number+1
}

// GroupTestProgress folds only consecutive numbered Go RUN/PASS records.
// Unlike the heuristic writer it never samples, strips or clips any other
// text. Keep existing range-like names literal to avoid ambiguous notation.
func GroupTestProgress(body string, limits Limits) (string, bool) {
	if strings.Contains(body, "..") && rangeName.MatchString(body) {
		return body, false
	}
	var p progress
	for line := range strings.SplitSeq(strings.TrimSuffix(body, "\n"), "\n") {
		p.add(line, limits)
		if p.overflow {
			return body, false
		}
	}
	p.flush(limits)
	if !p.used || p.overflow {
		return body, false
	}
	if strings.HasSuffix(body, "\n") {
		p.output.WriteByte('\n')
	}
	return p.output.String(), true
}

var rangeName = lazyre.New(`\[[0-9]+\.\.[0-9]+\]`)
