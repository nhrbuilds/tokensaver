package analyze

import (
	"fmt"
	"strconv"
	"strings"

	"tokensaver/internal/guard"
)

// Keep alignment spaces attached to their decimal field. The renderer
// will put any shared separator back into the literal template.
type cycleRow struct {
	before [17]string
	values [16]string
	count  int
}

func splitCycleRow(line string, row *cycleRow) bool {
	for i := 0; i < len(line); {
		if line[i] < '0' || line[i] > '9' {
			i++
			continue
		}
		end := decimalEnd(line, i)
		if end-i > 9 || row.count == len(row.values) {
			return false
		}
		for i > 0 && line[i-1] == ' ' {
			i--
		}
		row.before[row.count] += line[:i]
		row.values[row.count] = line[i:end]
		row.count++
		line = line[end:]
		i = 0
	}
	row.before[row.count] += line
	return true
}

func cycleNumber(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimLeft(s, " "), 10, 64)
	return n
}

// Compare a linear counter with periods of at most 32 blocks. Require
// two full periods, then verify even the final partial period. Stop at
// the first exception instead of extrapolating through it.
func sequencePrefix(col []string) (int, int) {
	start := cycleNumber(col[0])
	step := cycleNumber(col[1]) - start
	best := 2
	for best < len(col) && cycleNumber(col[best]) == start+int64(best)*step {
		best++
	}
	period := 0
	if best < len(col) {
		for p := 2; p <= min(32, len(col)/2); p++ {
			if col[p] != col[0] {
				continue
			}
			i := p
			for i < len(col) && col[i] == col[i-p] {
				i++
			}
			if i >= 2*p && i > best {
				best, period = i, p
			}
			if i == len(col) {
				break
			}
		}
	}
	return best, period
}

func sequenceField(col []string, period int) string {
	if period == 0 && col[0] == col[len(col)-1] {
		return col[0]
	}
	spaces, widest := len(col[0]), 0
	for _, v := range col {
		pad := len(v) - len(strings.TrimLeft(v, " "))
		spaces, widest = min(spaces, pad), max(widest, pad)
	}
	right := ""
	if widest > spaces {
		right = fmt.Sprintf(" right %d", len(col[0])-spaces)
	}
	var spec string
	if period != 0 {
		values := make([]string, period)
		for i, v := range col[:period] {
			values[i] = strings.TrimLeft(v, " ")
		}
		spec = "cycle " + strings.Join(values, " ")
	} else {
		spec = fmt.Sprintf("%s..%s step %+d", strings.TrimSpace(col[0]), strings.TrimSpace(col[len(col)-1]), cycleNumber(col[1])-cycleNumber(col[0]))
	}
	return col[0][:spaces] + "⟨" + spec + right + "⟩"
}

// Try one or two consecutive lines per block. Charge all matching rows
// against a common budget, including lookahead past a broken counter.
func cycleCandidate(lines []string, width int, budget *int) (string, int) {
	// After a literal window, avoid pairing a detail line with the next
	// record's less-indented heading. A missed match stays literal.
	if width == 2 {
		indent := func(s string) int { return len(s) - len(strings.TrimLeft(s, " \t")) }
		if indent(lines[0]) > indent(lines[1]) {
			return "", 0
		}
	}
	// Most unrelated rows can be dismissed without allocating columns.
	prefix := func(s string) string {
		i := strings.IndexAny(s, "0123456789")
		if i < 0 {
			return s
		}
		return strings.TrimRight(s[:i], " ")
	}
	for j := range width {
		if prefix(lines[j]) != prefix(lines[j+width]) {
			return "", 0
		}
	}
	var first cycleRow
	var cols [16][]string
	count := 0
	for count < 4096 && (count+1)*width <= min(len(lines), *budget) {
		var row cycleRow
		valid := true
		for j, s := range lines[count*width : (count+1)*width] {
			if !splitCycleRow(s, &row) {
				valid = false
				break
			}
			if j+1 < width {
				row.before[row.count] += "\n"
			}
		}
		if !valid || row.count == 0 {
			break
		}
		if count == 0 {
			first = row
			count++
			continue
		}
		if row.count != first.count || row.before != first.before {
			break
		}
		if count == 1 {
			for k, v := range first.values[:first.count] {
				cols[k] = make([]string, 1, 8)
				cols[k][0] = v
			}
		}
		for k, v := range row.values[:row.count] {
			cols[k] = append(cols[k], v)
		}
		count++
	}
	*budget -= count * width
	if count < 8 {
		return "", 0
	}
	end := count
	var periods [16]int
	for k := range first.count {
		n, p := sequencePrefix(cols[k])
		end = min(n, end)
		periods[k] = p
	}
	cyclic := false
	for _, p := range periods {
		if p*2 > end {
			return "", count * width
		}
		cyclic = cyclic || p != 0
	}
	if !cyclic || end < 8 {
		return "", count * width
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[cycles %d × %d lines, advance together]\n", end, width)
	for k := range first.count {
		b.WriteString(first.before[k])
		b.WriteString(sequenceField(cols[k][:end], periods[k]))
	}
	b.WriteString(first.before[first.count])
	b.WriteByte('\n')
	return b.String(), end * width
}

func renderCycles(text string, rows rowSet, protected func(string) bool) string {
	if strings.Contains(text, guard.CyclePrefix) {
		return ""
	}
	var out strings.Builder
	changed := false
	budget := len(rows.lines) * 6
	for i := 0; i < len(rows.lines); {
		end := i
		for end < len(rows.lines) && (rows.keep == nil || !rows.keep[end]) && len(rows.lines[end]) <= 2048 && !protected(rows.lines[end]) {
			end++
		}
		for i < end {
			skip := 1
			for w := 1; w <= 2 && i+8*w <= end && budget >= 8*w; w++ {
				block, n := cycleCandidate(rows.lines[i:end], w, &budget)
				if n == 0 {
					continue
				}
				skip = n
				if block != "" {
					raw := strings.Join(rows.lines[i:i+n], "\n") + "\n"
					if len(block) < len(raw) && estimate(block) < estimate(raw) && guard.ExactCycles(raw, block) {
						out.WriteString(block)
						changed = true
						i += n
						skip = 0
					}
				}
				break
			}
			for _, s := range rows.lines[i : i+skip] {
				out.WriteString(s)
				out.WriteByte('\n')
			}
			i += skip
		}
		if i < len(rows.lines) {
			out.WriteString(rows.lines[i])
			out.WriteByte('\n')
			i++
		}
	}
	if !changed || out.Len() >= len(text) || !guard.ExactCycles(text, out.String()) {
		return ""
	}
	return out.String()
}

// CyclicRecords is a fallback for oversized numbered lookups. A cycle
// is useful for orientation but shouldn't be the source of a requested
// value. Leave matching rows, diagnostics and adjacent lines verbatim.
func CyclicRecords(text, questions string) (string, bool) {
	if !tableEligible(text) || !strings.HasSuffix(text, "\n") || strings.ContainsAny(text, "\x00\x1b") {
		return "", false
	}
	numbers := recordNumbers(questions)
	if len(numbers) == 0 {
		return "", false
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	rows := protectedRows(text, lines, numbers)
	if rows.keep == nil {
		return "", false
	}
	pinned := make([]bool, len(lines))
	matched := false
	for i, keep := range rows.keep {
		if keep {
			matched = matched || mentionsNumber(lines[i], numbers)
			for j := max(i-1, 0); j <= min(i+1, len(lines)-1); j++ {
				pinned[j] = true
			}
		}
	}
	if !matched {
		return "", false
	}
	rows.keep = pinned
	view := renderCycles(text, rows, func(string) bool { return false })
	if view == "" || estimate(view)+48 >= estimate(text) {
		return "", false
	}
	return view, true
}
