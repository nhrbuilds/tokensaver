package analyze

import (
	"fmt"
	"strings"
)

// A table can have regular counters alongside arbitrary IDs. Only remove
// a column when all values follow one decimal progression. The complete
// independent table replay checks padding and the actual bytes.
func numberedColumns(parts []string, values string, n int) string {
	cols := make([][]string, len(parts)-1)
	for row := range strings.SplitSeq(strings.TrimSuffix(values, "\n"), "\n") {
		for i := range cols {
			field, tail, _ := strings.Cut(row, " ")
			cols[i] = append(cols[i], field)
			row = tail
		}
	}
	var template strings.Builder
	var literal [][]string
	changed, ranges := false, false
	for k, col := range cols {
		template.WriteString(parts[k])
		prefix, seq := numericColumn(col)
		if seq != nil {
			end, period := sequencePrefix(seq)
			if end == len(seq) && period == 0 && seq[0] != seq[len(seq)-1] {
				template.WriteString(prefix)
				template.WriteString(sequenceField(seq, 0))
				ranges, changed = true, true
				continue
			}
			// An unpadded numbered filename can share its stem. Keep all
			// irregular IDs and zero-padded filenames intact in the data.
			if len(prefix) >= 2 && strings.HasPrefix(parts[k+1], ".") && !hasZeroPad(seq) {
				template.WriteString(prefix)
				col = seq
				changed = true
			}
		}
		literal = append(literal, col)
		fmt.Fprintf(&template, "⟨%d⟩", len(literal))
	}
	if !changed || len(literal) == 0 {
		return ""
	}
	var body strings.Builder
	fmt.Fprintf(&body, "[rows %d, substitute columns left to right", n)
	if ranges {
		body.WriteString(" and advance ranges together")
	}
	body.WriteString("]\n")
	body.WriteString(template.String())
	body.WriteString(parts[len(parts)-1])
	for row := range n {
		body.WriteByte('\n')
		for i, col := range literal {
			if i > 0 {
				body.WriteByte(' ')
			}
			body.WriteString(col[row])
		}
	}
	body.WriteByte('\n')
	return body.String()
}

func numericColumn(values []string) (string, []string) {
	i := strings.IndexAny(values[0], "0123456789")
	if i < 0 {
		return "", nil
	}
	prefix := values[0][:i]
	seq := make([]string, len(values))
	for j, val := range values {
		s, ok := strings.CutPrefix(val, prefix)
		if !ok || len(s) < 1 || len(s) > 9 || decimalEnd(s, 0) != len(s) {
			return "", nil
		}
		seq[j] = s
	}
	return prefix, seq
}

func hasZeroPad(seq []string) bool {
	for _, s := range seq {
		if len(s) > 1 && s[0] == '0' {
			return true
		}
	}
	return false
}
