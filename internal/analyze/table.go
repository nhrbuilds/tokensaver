package analyze

import (
	"fmt"
	"strings"

	"tokensaver/internal/guard"
)

const tablePrefix = "[rows "

func fieldByte(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_'
}

func nextField(s string) (string, string, string) {
	i := 0
	for i < len(s) && !fieldByte(s[i]) {
		i++
	}
	j := i
	for j < len(s) && fieldByte(s[j]) {
		j++
	}
	return s[:i], s[i:j], s[j:]
}

// Infer literal parts from two adjacent rows. Never abbreviate individual
// values, interpolate IDs, drop exceptions or permit a missing field.
func rowPattern(a, b string) ([]string, bool) {
	if len(a) < 12 || len(a) > 2048 || len(b) > 2048 || a == b {
		return nil, false
	}
	short := len(a) < 64
	var pieces []string
	start := a
	for len(a) > 0 {
		left, u, tail := nextField(a)
		right, v, rest := nextField(b)
		if left != right || (u == "") != (v == "") {
			return nil, false
		}
		if u != v {
			if len(pieces) == 8 {
				return nil, false
			}
			pieces = append(pieces, start[:len(start)-len(a)+len(left)])
			start = tail
		}
		a = tail
		b = rest
	}
	if b != "" || len(pieces) == 0 {
		return nil, false
	}
	// A short row needs a visible shared prefix. Otherwise a column
	// could separate a leading label from the record it identifies.
	if short && pieces[0] == "" {
		return nil, false
	}
	return append(pieces, start), true
}

func rowFields(line string, parts []string) (string, bool) {
	var out strings.Builder
	for i, p := range parts[:len(parts)-1] {
		rest, ok := strings.CutPrefix(line, p)
		if !ok || rest == "" || !fieldByte(rest[0]) {
			return "", false
		}
		n := 1
		for n < len(rest) && fieldByte(rest[n]) {
			n++
		}
		if i > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(rest[:n])
		line = rest[n:]
	}
	return out.String(), line == parts[len(parts)-1]
}

func tableEligible(text string) bool {
	return len(text) <= 2<<20 && !strings.Contains(text, tablePrefix) && !strings.Contains(text, "⟨") && !strings.Contains(text, "[repeat ") && strings.Count(text, "\n") <= 20000
}

func columnBlock(parts []string, values string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[rows %d, substitute columns left to right]\n", n)
	for k, literal := range parts {
		if k > 0 {
			fmt.Fprintf(&b, "⟨%d⟩", k)
		}
		b.WriteString(literal)
	}
	b.WriteByte('\n')
	b.WriteString(values)
	return b.String()
}

func renderColumns(text string, rows rowSet, protected func(string) bool, console bool) (string, bool) {
	lines, keep := rows.lines, rows.keep
	var out strings.Builder
	changed := false
	for i := 0; i < len(lines); {
		if i+6 <= len(lines) && !strings.Contains(lines[i], "\n") && !strings.Contains(lines[i+1], "\n") {
			if parts, ok := rowPattern(lines[i], lines[i+1]); ok {
				var values strings.Builder
				j := i
				for ; j < len(lines); j++ {
					if keep != nil && keep[j] || len(lines[j]) > 2048 || strings.Contains(lines[j], "\n") {
						break
					}
					fields, match := rowFields(lines[j], parts)
					if !match || protected(lines[j]) {
						break
					}
					values.WriteString(fields)
					values.WriteByte('\n')
				}
				if j-i >= 6 {
					table := columnBlock(parts, values.String(), j-i)
					if console && j-i >= 16 {
						if other := numberedColumns(parts, values.String(), j-i); other != "" && len(other) < len(table) && estimate(other) < estimate(table) {
							table = other
						}
					}
					// Short lines only pay off in long runs. Charge the header
					// here so a profitable block cannot subsidize a bad one.
					size, cost := 0, 0
					for _, line := range lines[i:j] {
						size += len(line) + 1
						cost += estimate(line) + 1
					}
					if len(table) < size && estimate(table) < cost {
						out.WriteString(table)
						changed = true
					} else {
						for _, line := range lines[i:j] {
							out.WriteString(line)
							out.WriteByte('\n')
						}
					}
					i = j
					continue
				}
			}
		}
		out.WriteString(lines[i])
		out.WriteByte('\n')
		i++
	}
	view := out.String()
	return view, changed && len(view) < len(text) && guard.ExactRows(text, view)
}
