package guard

import (
	"strconv"
	"strings"

	"tokensaver/internal/lazyre"
)

// MaxSeriesWidth bounds the number of literal lines in one replay block.
const MaxSeriesWidth = 16

var repeatHeader = lazyre.New(`^\[repeat ([1-9][0-9]{0,5}) × ([1-9][0-9]?) lines(, ranges( \+1)? together)?\]$`)
var seriesField = lazyre.New(`⟨([0-9]{1,10})\.\.([0-9]{1,10})(?: step ([+-][1-9][0-9]{0,8}))?⟩`)

type seriesPart struct {
	literal     string
	first, step int64
	width       int
}

type tableMode int

const (
	noTables tableMode = iota
	plainTables
	consoleTables
)

// replaySeries interprets the printed notation independently of the encoder.
// emit must stop at the caller's byte budget. Never allocate based on a count
// or endpoint from the input. Templates are literal, never recursive.
func replaySeries(view string, tables tableMode, emit func(string) bool) bool {
	seenTable := false
	for len(view) > 0 {
		line, tail, lf := strings.Cut(view, "\n")
		if tables != noTables && strings.HasPrefix(line, "[rows ") {
			var ok bool
			seenTable = true
			if view, ok = replayTable(line, tail, tables == consoleTables, emit); !ok {
				return false
			}
			continue
		}
		if !strings.HasPrefix(line, "[repeat ") {
			if !emit(view[:len(view)-len(tail)]) {
				return false
			}
			view = tail
			continue
		}
		m := repeatHeader.FindStringSubmatch(line)
		if m == nil || !lf {
			return false
		}
		n, _ := strconv.Atoi(m[1])
		width, _ := strconv.Atoi(m[2])
		if n < 4 || n > 100000 || width > MaxSeriesWidth {
			return false
		}
		view = tail
		start := view
		for range width {
			if view == "" {
				return false
			}
			line, view, lf = strings.Cut(view, "\n")
			if len(line) > 4096 || strings.HasPrefix(line, "[repeat ") {
				return false
			}
		}
		block := strings.TrimSuffix(start[:len(start)-len(view)], "\n")
		fields := seriesField.Regexp().FindAllStringSubmatchIndex(block, 33)
		if len(fields) > 32 || (len(fields) > 0) != (m[3] != "") || strings.Count(block, "⟨") != len(fields) {
			return false
		}
		parts := make([]seriesPart, 0, len(fields))
		pos := 0
		for _, f := range fields {
			a, z := block[f[2]:f[3]], block[f[4]:f[5]]
			first, _ := strconv.ParseInt(a, 10, 64)
			last, _ := strconv.ParseInt(z, 10, 64)
			step := int64(1)
			if (f[6] >= 0) != (m[4] == "") {
				return false
			}
			if f[6] >= 0 {
				step, _ = strconv.ParseInt(block[f[6]:f[7]], 10, 64)
			}
			if first+int64(n-1)*step != last {
				return false
			}
			digits := 0
			if a[0] == '0' && len(a) > 1 {
				digits = len(a)
			}
			if len(z) != max(digits, len(strconv.FormatInt(last, 10))) {
				return false
			}
			parts = append(parts, seriesPart{block[pos:f[0]], first, step, digits})
			pos = f[1]
		}
		for i := range n {
			for _, p := range parts {
				value := strconv.FormatInt(p.first+int64(i)*p.step, 10)
				if !emit(p.literal) || len(value) < p.width && !emit("0000000000"[:p.width-len(value)]) || !emit(value) {
					return false
				}
			}
			if !emit(block[pos:]) || (i+1 < n || lf) && !emit("\n") {
				return false
			}
		}
	}
	return tables == noTables || seenTable
}

// ExactSeries checks every original byte, including blank lines and final LF.
func ExactSeries(raw, view string) bool {
	return exactSeries(raw, view, noTables)
}

func exactSeries(raw, view string, tables tableMode) bool {
	ok := replaySeries(view, tables, func(s string) bool {
		var matched bool
		raw, matched = strings.CutPrefix(raw, s)
		return matched
	})
	return ok && len(raw) == 0
}

func sameSeries(raw, view []byte) bool {
	return ExactSeries(string(raw), string(view))
}

// ExpandSeries returns no partial text on malformed or oversized input.
func ExpandSeries(view string, limit int) (string, bool) {
	return ExpandPacked(view, limit, false)
}

// ExpandPacked enables row templates only for formats that reserve the
// marker. A v1 stream may contain literal rows starting with "[rows ".
func ExpandPacked(view string, limit int, tables bool) (string, bool) {
	var b strings.Builder
	mode := noTables
	if tables {
		mode = plainTables
	}
	if limit < 0 || !replaySeries(view, mode, func(s string) bool {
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
