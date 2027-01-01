package analyze

import (
	"fmt"
	"strconv"
	"strings"

	"tokensaver/internal/guard"
)

// A series represents consecutive copies of a block. Each marked decimal
// advances by a fixed step. Verify every copy, including padding.
type counter struct {
	start, end, value, width, step int
}

func decimalEnd(s string, pos int) int {
	for pos < len(s) && s[pos] >= '0' && s[pos] <= '9' {
		pos++
	}
	return pos
}

// Compare literal runs before allocating the joined block. Most unrelated
// lines differ within the first few characters or at the first number.
func counters(a, b string, offset int, fields []counter, steps bool) ([]counter, bool) {
	if a == b {
		return fields, true
	}
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		end := decimalEnd(a, i)
		if end == i {
			if a[i] != b[j] {
				return nil, false
			}
			i++
			j++
			continue
		}
		nextEnd := decimalEnd(b, j)
		if nextEnd == j {
			return nil, false
		}
		u, v := a[i:end], b[j:nextEnd]
		if u != v {
			if len(u) > 9 || len(v) > 9 || len(fields) >= 32 {
				return nil, false
			}
			n, _ := strconv.Atoi(u)
			next, _ := strconv.Atoi(v)
			if next == n || !steps && next != n+1 {
				return nil, false
			}
			width := 0
			if len(u) > 1 && u[0] == '0' {
				width = len(u)
			}
			fields = append(fields, counter{offset + i, offset + end, n, width, next - n})
		}
		i, j = end, nextEnd
	}
	return fields, i == len(a) && j == len(b)
}

func expandBlock(first string, fields []counter, offset int, ranges, stepped bool) string {
	if len(fields) == 0 {
		return first
	}
	var b strings.Builder
	pos := 0
	for _, f := range fields {
		b.WriteString(first[pos:f.start])
		if ranges {
			b.WriteString("⟨" + first[f.start:f.end] + "..")
		}
		n := int64(f.value) + int64(offset)*int64(f.step)
		if n < 0 || n > 9999999999 {
			return ""
		}
		value := strconv.FormatInt(n, 10)
		if pad := f.width - len(value); pad > 0 {
			b.WriteString(strings.Repeat("0", pad))
		}
		b.WriteString(value)
		if ranges {
			if stepped {
				fmt.Fprintf(&b, " step %+d", f.step)
			}
			b.WriteString("⟩")
		}
		pos = f.end
	}
	b.WriteString(first[pos:])
	return b.String()
}

// With arbitrary strides, almost any pair of data rows suggests a pattern.
// Reject it against the third row before allocating or joining whole blocks.
// The full expansion check still runs for every surviving candidate.
func followsPair(first, third string, fields []counter, offset int) bool {
	if len(fields) == 0 {
		return first == third
	}
	var buf [20]byte
	pos := 0
	for _, f := range fields {
		n := int64(f.value) + 2*int64(f.step)
		if n < 0 {
			return false
		}
		var ok bool
		if third, ok = strings.CutPrefix(third, first[pos:f.start-offset]); !ok {
			return false
		}
		digits := strconv.AppendInt(buf[:0], n, 10)
		if pad := f.width - len(digits); pad > 0 {
			if third, ok = strings.CutPrefix(third, "0000000000"[:pad]); !ok {
				return false
			}
		}
		if len(third) < len(digits) || third[:len(digits)] != string(digits) {
			return false
		}
		third = third[len(digits):]
		pos = f.end - offset
	}
	return first[pos:] == third
}

// compactSeries never consumes a nonmatching row. Work on bounded blocks
// only, and retain the literal form whenever a marker would cost more.
func compactSeries(lines []string, maxWidth int) ([]string, bool) {
	return compactRuns(lines, maxWidth, false)
}

func compactRuns(lines []string, maxWidth int, steps bool) ([]string, bool) {
	if len(lines) < 4 || len(lines) > 100000 {
		return lines, false
	}
	out := make([]string, 0, min(128, len(lines)))
	changed := false
	for i := 0; i < len(lines); {
		width, count := 0, 0
		best := ""
		for w := 1; w <= maxWidth && i+4*w <= len(lines); w++ {
			var scratch [4]counter
			fields := scratch[:0]
			valid, offset := true, 0
			for row := range w {
				a, b := lines[i+row], lines[i+w+row]
				if len(a) > 2048 || len(b) > 2048 || strings.Contains(a, "⟨") || strings.HasPrefix(a, "@@") || strings.HasPrefix(a, "[repeat ") {
					valid = false
					break
				}
				base := len(fields)
				fields, valid = counters(a, b, offset, fields, steps)
				if !valid || steps && !followsPair(a, lines[i+2*w+row], fields[base:], offset) {
					valid = false
					break
				}
				offset += len(a) + 1
			}
			if !valid {
				continue
			}
			first := strings.Join(lines[i:i+w], "\n")
			n := 1
			for ; i+(n+1)*w <= len(lines); n++ {
				block := lines[i+n*w : i+(n+1)*w]
				size := w - 1
				for _, s := range block {
					size += len(s)
				}
				if size == 0 && len(fields) > 0 || size > len(first)+len(fields)*10 || expandBlock(first, fields, n, false, false) != strings.Join(block, "\n") {
					break
				}
			}
			if n < 4 {
				continue
			}
			marker := fmt.Sprintf("[repeat %d × %d lines]", n, w)
			if len(fields) > 0 {
				marker = fmt.Sprintf("[repeat %d × %d lines, ranges +1 together]", n, w)
			}
			stepped := false
			for _, f := range fields {
				if f.step != 1 {
					stepped = true
					marker = fmt.Sprintf("[repeat %d × %d lines, ranges together]", n, w)
					break
				}
			}
			candidate := marker + "\n" + expandBlock(first, fields, n-1, true, stepped)
			if len(candidate) < n*(len(first)+1)-1 && estimate(candidate) < n*estimate(first) {
				width, count, best = w, n, candidate
				break
			}
		}
		if width == 0 {
			out = append(out, lines[i])
			i++
			continue
		}
		out = append(out, best)
		changed = true
		i += width * count
	}
	return out, changed
}

// Cheap comparison of word pieces, decimal groups and punctuation.
// Exact model-specific counting stays in the benchmark.
func estimate(s string) int {
	count, run := 0, 0
	var last byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		var kind byte
		switch {
		case c >= '0' && c <= '9':
			kind = 3
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z':
			kind = 5
		case c == ' ' || c == '\t':
			kind = 16
		default:
			kind = 1
		}
		if kind != last || run == int(kind) {
			run = 0
		}
		if run == 0 {
			count++
		}
		run++
		last = kind
	}
	return count
}

// VerifiedSeries groups repeated text only when an independent replay matches
// the input. Keep warning and diagnostic lines out of templates, even when
// they differ only by an incrementing error code.
func VerifiedSeries(text string) (string, bool) {
	return verifiedSeries(text, nil, 6)
}

// VerifiedRecords additionally handles stepped counters in logs and data
// files. Keep every row with a number mentioned in any question literal.
// Thus finding job-007 does not require interpolating a numbered range.
func VerifiedRecords(text, questions string) (string, bool) {
	return verifiedSeries(text, recordNumbers(questions), 6)
}

func recordNumbers(questions string) map[string]bool {
	numbers := map[string]bool{}
	for i := 0; i < len(questions); {
		end := decimalEnd(questions, i)
		if end == i {
			i++
			continue
		}
		numbers[strings.TrimLeft(questions[i:end], "0")] = true
		i = end
	}
	return numbers
}

func mentionsNumber(line string, numbers map[string]bool) bool {
	if len(numbers) == 0 {
		return false
	}
	for i := 0; i < len(line); {
		end := decimalEnd(line, i)
		if end == i {
			i++
			continue
		}
		if numbers[strings.TrimLeft(line[i:end], "0")] {
			return true
		}
		i = end
	}
	return false
}

func verifiedSeries(text string, numbers map[string]bool, width int) (string, bool) {
	if len(text) < 256 || strings.Contains(text, "[repeat ") || strings.Contains(text, "⟨") ||
		strings.Count(text, "\n") >= 100000 {
		return text, false
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	out := protectedRows(text, lines, numbers).compact(width, numbers != nil).lines
	if len(out) == len(lines) {
		return text, false
	}
	view := strings.Join(out, "\n")
	if strings.HasSuffix(text, "\n") {
		view += "\n"
	}
	if len(view)+48 >= len(text) || !guard.ExactSeries(text, view) {
		return text, false
	}
	return view, true
}

// Keep diagnostics and numbers from the question literal through both passes.
func protectedRows(text string, lines []string, numbers map[string]bool) rowSet {
	rows := rowSet{lines: lines}
	danger := guard.HasDiagnostic([]byte(text))
	for i, line := range lines {
		if mentionsNumber(line, numbers) || sensitiveLog.MatchString(line) || danger && guard.HasDiagnostic([]byte(line)) {
			if rows.keep == nil {
				rows.keep = make([]bool, len(lines))
			}
			rows.keep[i] = true
		}
	}
	return rows
}

// Only try a complete, replayable report after the usual human-readable
// analyzer recognized the input. Keep the simpler view when sizes are close.
func preferSeries(raw []byte, normal Result) Result {
	if len(raw) < 1024 || len(normal.Text) < 512 || !normal.Cut {
		return normal
	}
	if view, _ := packSeries(string(raw), nil, 0, 0); view != "" && len(view) < len(normal.Text)*3/4 && estimate(view) < estimate(normal.Text)*3/4 {
		return Result{Text: view, Cut: true}
	}
	return normal
}
