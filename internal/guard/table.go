package guard

import (
	"strconv"
	"strings"
)

// replayTable consumes exactly one template and its values. Neither a
// template nor a field can introduce another instruction. Emit in pieces so
// that even a malformed table cannot allocate beyond the caller's budget.
func replayTable(header, view string, console bool, emit func(string) bool) (string, bool) {
	const simple = ", substitute columns left to right]"
	const advanced = ", substitute columns left to right and advance ranges together]"
	suffixMark := simple
	if console && strings.HasSuffix(header, advanced) {
		suffixMark = advanced
	}
	count, ok := strings.CutSuffix(strings.TrimPrefix(header, "[rows "), suffixMark)
	n, err := strconv.Atoi(count)
	if !ok || err != nil || n < 6 || n > 20000 || strconv.Itoa(n) != count {
		return "", false
	}
	template, view, ok := strings.Cut(view, "\n")
	if !ok || len(template) > 4096 || strings.Contains(template, "[repeat ") || strings.Contains(template, "[rows ") {
		return "", false
	}
	var parts []cyclePart
	fields := 0
	for strings.Contains(template, "⟨") {
		if len(parts) == 8 {
			return "", false
		}
		left, tail, _ := strings.Cut(template, "⟨")
		spec, right, ok := strings.Cut(tail, "⟩")
		if !ok {
			return "", false
		}
		part := cyclePart{literal: left}
		if spec == strconv.Itoa(fields+1) {
			fields++
		} else if suffixMark != advanced || !cycleRange.MatchString(spec) || !part.parse(spec, n) {
			return "", false
		}
		parts = append(parts, part)
		template = right
	}
	if fields == 0 || (fields != len(parts)) != (suffixMark == advanced) {
		return "", false
	}
	suffix := template + "\n"
	for i := range n {
		line, tail, ok := strings.Cut(view, "\n")
		if !ok || len(line) > 2048 {
			return "", false
		}
		view = tail
		remaining := fields
		for _, part := range parts {
			if !emit(part.literal) {
				return "", false
			}
			if part.step != 0 {
				if !emit(part.at(i)) {
					return "", false
				}
				continue
			}
			remaining--
			field, rest, hasNext := strings.Cut(line, " ")
			if field == "" || hasNext != (remaining > 0) {
				return "", false
			}
			for i := range len(field) {
				c := field[i]
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_') {
					return "", false
				}
			}
			if !emit(field) {
				return "", false
			}
			line = rest
		}
		if !emit(suffix) {
			return "", false
		}
	}
	return view, true
}

// ExactRows checks mixed repeat and column groups without first allocating
// the original. The comparison includes final line feeds.
func ExactRows(raw, view string) bool {
	return exactSeries(raw, view, consoleTables)
}
