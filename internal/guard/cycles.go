package guard

import (
	"strconv"
	"strings"

	"tokensaver/internal/lazyre"
)

// CyclePrefix is reserved only in v3. A v1 or v2 input may contain a literal
// header with this spelling. All values in a cycle are decimal strings.
const CyclePrefix = "[cycles "

var cycleHeader = lazyre.New(`^\[cycles ([1-9][0-9]{0,3}) × ([12]) lines, advance together\]$`)
var cycleRange = lazyre.New(`^([0-9]{1,9})\.\.([0-9]{1,9}) step ([+-][1-9][0-9]{0,8})$`)

type cyclePart struct {
	literal      string
	values       []string
	first, step  int64
	zeros, width int
}

func (p *cyclePart) parse(spec string, n int) bool {
	body, width, right := strings.Cut(spec, " right ")
	if right {
		w, err := strconv.Atoi(width)
		if err != nil || w < 2 || w > 32 || strconv.Itoa(w) != width {
			return false
		}
		p.width = w
	}
	if list, ok := strings.CutPrefix(body, "cycle "); ok {
		if len(list) > 319 {
			return false
		}
		p.values = strings.Split(list, " ")
		if len(p.values) < 2 || len(p.values) > 32 || 2*len(p.values) > n {
			return false
		}
		for _, v := range p.values {
			if len(v) < 1 || len(v) > 9 || strings.Trim(v, "0123456789") != "" {
				return false
			}
		}
		return true
	}
	m := cycleRange.FindStringSubmatch(body)
	if m == nil {
		return false
	}
	p.first, _ = strconv.ParseInt(m[1], 10, 64)
	p.step, _ = strconv.ParseInt(m[3], 10, 64)
	if len(m[1]) > 1 && m[1][0] == '0' {
		p.zeros = len(m[1])
	}
	last := p.first + int64(n-1)*p.step
	return last >= 0 && p.at(n-1) == m[2]
}

func (p cyclePart) at(i int) string {
	if len(p.values) > 0 {
		return p.values[i%len(p.values)]
	}
	s := strconv.FormatInt(p.first+int64(i)*p.step, 10)
	if len(s) < p.zeros {
		return "000000000"[:p.zeros-len(s)] + s
	}
	return s
}

// Replay directly into a bounded writer or a byte comparison. A generated
// field can't introduce another marker. A block must have a real cycle.
func replayCycles(view string, emit func(string) bool) bool {
	seen := false
	for view != "" {
		header, tail, ok := strings.Cut(view, "\n")
		if !ok {
			return false
		}
		if !strings.HasPrefix(header, CyclePrefix) {
			if !emit(view[:len(header)+1]) {
				return false
			}
			view = tail
			continue
		}
		m := cycleHeader.FindStringSubmatch(header)
		if m == nil {
			return false
		}
		n, _ := strconv.Atoi(m[1])
		if n < 8 || n > 4096 {
			return false
		}
		view = tail
		for range int(m[2][0] - '0') {
			var line string
			line, view, ok = strings.Cut(view, "\n")
			if !ok || len(line) > 4096 || strings.HasPrefix(line, CyclePrefix) {
				return false
			}
		}
		block := tail[:len(tail)-len(view)]
		var parts []cyclePart
		cyclic := false
		for {
			prefix, rest, more := strings.Cut(block, "⟨")
			if !more {
				break
			}
			spec, next, closed := strings.Cut(rest, "⟩")
			part := cyclePart{literal: prefix}
			if !closed || len(parts) >= 16 || !part.parse(spec, n) {
				return false
			}
			cyclic = cyclic || len(part.values) > 0
			parts = append(parts, part)
			block = next
		}
		if !cyclic {
			return false
		}
		seen = true
		for i := range n {
			for _, p := range parts {
				value := p.at(i)
				if !emit(p.literal) || len(value) < p.width && !emit(strings.Repeat(" ", p.width-len(value))) || !emit(value) {
					return false
				}
			}
			if !emit(block) {
				return false
			}
		}
	}
	return seen
}

// ExactCycles compares every byte, including spaces and the final newline.
func ExactCycles(raw, view string) bool {
	return replayCycles(view, func(s string) bool {
		var ok bool
		raw, ok = strings.CutPrefix(raw, s)
		return ok
	}) && raw == ""
}

// ExpandCycles decodes a v3 body without trusting its advertised size.
func ExpandCycles(view string, limit int) (string, bool) {
	var b strings.Builder
	if !replayCycles(view, func(s string) bool {
		if len(s) > limit-b.Len() {
			return false
		}
		b.WriteString(s)
		return true
	}) {
		return "", false
	}
	return b.String(), true
}
