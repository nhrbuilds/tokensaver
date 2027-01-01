// Package condense renders tool output for an agent. The default writer,
// built with Alloc, is lossless: it keeps every byte except the ANSI escapes
// a caller asks to strip, so a reader never has to wonder whether a diagnostic
// was omitted. The bounded writer, built with Heuristic, retains a head, tail
// and a sample of diagnostics; it runs only when a caller explicitly requests
// it, because it can drop content.
package condense

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
	"unicode/utf8"
)

// LosslessCeiling bounds the bytes a lossless writer keeps so a pathological
// input cannot exhaust memory. Past it the writer reports overflow instead of
// dropping content on its own: command paths fall back to the raw output,
// budgeted reads refuse. It is deliberately generous; real outputs reach it
// only when the raw output is already too large to be worth keeping.
const LosslessCeiling = 8 << 20

type Limits struct {
	Chars, Lines int
	Strip        bool
}

var critical = lazyre.New(`(?i)\b(fatal|panic|exception|segfault)\b`)
var diagnostic = lazyre.New(`(?i)\b(errors?|fail(ed|ure|ures)?|denied|undefined|not found)\b|[.][a-z0-9_+-]+:[0-9]+:|[a-z_/]:[0-9]+:[0-9]+\b`)
var warning = lazyre.New(`(?i)\bwarn(ing)?s?\b`)
var ansi = lazyre.New("\x1b\\[[0-?]*[ -/]*[@-~]")

type Writer struct {
	Limits
	Original             int64
	Compact              bool
	Focus                *Focus
	longLine             bool
	progress             progress
	head, tail           []string
	Match                string
	lineNo               int
	excerpt              string
	samples              [3][]string
	used                 [3]int
	partial              []byte
	headChars, tailChars int
	clipped, lastBlank   bool
	// lossless keeps every byte of the input except stripped ANSI escapes.
	// It is the default: head/tail cuts, omission markers and diagnostic
	// sampling all drop content, so they run only when a caller explicitly
	// opts in with Compact or Focus.
	lossless bool
	// lossBuf accumulates the lossless body; lossOver reports that the
	// ceiling was hit, which the caller resolves (raw passthrough or refusal).
	lossBuf  []byte
	lossOver bool
	matches  literalMatches
}

// Alloc retains the whole body or, for a literal lookup, just the numbered
// source lines. Use FinishChecked to detect an over-budget search.
func Alloc(match string, l Limits) *Writer {
	w := &Writer{Limits: l, Match: match}
	w.lossless = true
	return w
}

// Heuristic returns the bounded condensing writer used only when a caller
// explicitly asked for it with Compact or Focus.
func Heuristic(l Limits) *Writer {
	return &Writer{Limits: l}
}

// Overflowed reports that a lossless writer hit its ceiling and the caller
// must fall back to the raw output or refuse.
func (w *Writer) Overflowed() bool { return w.lossOver }

// lossWrite retains the input verbatim. ANSI stripping runs once, at Finish,
// over the whole buffer, so an escape sequence split across two writes is
// still removed exactly. It never drops a line, so the result is complete
// whenever Overflowed is false.
func (w *Writer) lossWrite(p []byte) (int, error) {
	if w.lossOver {
		return len(p), nil
	}
	if len(w.lossBuf)+len(p) > LosslessCeiling {
		w.lossOver = true
		w.lossBuf = nil
		return len(p), nil
	}
	w.lossBuf = append(w.lossBuf, p...)
	return len(p), nil
}

// lossBody returns the retained bytes. With no strip request they are
// verbatim; the explicit --strip-noise request removes ANSI escapes, trailing
// spaces and repeated blank lines, as its documented contract says.
func (w *Writer) lossBody() []byte {
	if w.Limits.Strip {
		return stripNoise(w.lossBuf)
	}
	return w.lossBuf
}

// stripNoise implements the opt-in --strip-noise contract. It is the only
// lossless-path code that can drop bytes, and only when a caller asked.
func stripNoise(p []byte) []byte {
	text := string(stripANSI(p))
	var out strings.Builder
	out.Grow(len(text))
	lastBlank, first := false, true
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" && lastBlank {
			continue
		}
		if !first {
			out.WriteByte('\n')
		}
		first = false
		lastBlank = line == ""
		out.WriteString(line)
	}
	return []byte(out.String())
}

// stripANSI removes terminal color and control sequences from a complete
// buffer. It is pure: only bytes that are not information are dropped.
func stripANSI(p []byte) []byte {
	if !bytes.ContainsRune(p, 0x1b) {
		return p
	}
	var out []byte
	i := 0
	for i < len(p) {
		if p[i] != 0x1b || i+1 >= len(p) {
			out = append(out, p[i])
			i++
			continue
		}
		switch p[i+1] {
		case '[': // CSI: parameter and intermediate bytes then a final byte
			j := i + 2
			for j < len(p) && p[j] >= 0x20 && p[j] <= 0x3f {
				j++
			}
			for j < len(p) && p[j] >= 0x20 && p[j] <= 0x2f {
				j++
			}
			if j < len(p) && p[j] >= 0x40 && p[j] <= 0x7e {
				i = j + 1
				continue
			}
			// Incomplete sequence: keep the ESC and stop.
			out = append(out, p[i])
			i++
		case ']': // OSC: runs to BEL or ST
			j := i + 2
			for j < len(p) {
				if p[j] == 0x07 {
					j++
					break
				}
				if p[j] == 0x1b && j+1 < len(p) && p[j+1] == '\\' {
					j += 2
					break
				}
				j++
			}
			if j > len(p) {
				j = len(p)
			}
			i = j
		default:
			// A two-byte escape (e.g. ESC ( B) or a lone ESC.
			if i+1 < len(p) && p[i+1] >= 0x20 && p[i+1] <= 0x2f {
				i += 2
			} else {
				i++
			}
		}
	}
	return out
}

// Full returns a non-search lossless body with ANSI removed when requested. Callers
// must check Overflowed first.
func (w *Writer) Full() string {
	return string(w.lossBody())
}

// Refusal renders the caller's error within the limits, so an over-budget
// view is reported instead of silently truncated.
func (w *Writer) Refusal(err error) string {
	return WithError(err, "", w.Limits)
}

func (w *Writer) Write(p []byte) (int, error) {
	n := len(p)
	w.Original += int64(n)
	if w.lossless {
		if w.Match != "" {
			w.matches.write(p, w.Match, w.Limits)
			return n, nil
		}
		return w.lossWrite(p)
	}
	if w.Chars < 1 {
		// A zero or negative char limit is invalid (callers validate
		// 1-262144) but must never hang the write loop: the window
		// arithmetic below needs at least one retained character.
		w.Chars = 1
	}
	if w.Lines < 1 {
		// Same for the line limit: Finish's head and tail arithmetic
		// subtracts from it and would slice out of range.
		w.Lines = 1
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			i = len(p)
		}
		// Compact in chunks to amortize copies even for single-byte writes.
		chunk := p[:i]
		for len(chunk) > 0 {
			window := max(w.Chars, len(w.Match))
			take := min(len(chunk), 8*window-len(w.partial))
			w.partial = append(w.partial, chunk[:take]...)
			chunk = chunk[take:]
			if len(w.partial) == 8*window {
				if w.Match != "" {
					// Retain an excerpt and overlap so a match spanning chunks is visible.
					if i := bytes.Index(w.partial, []byte(w.Match)); i >= 0 && i+window <= len(w.partial) && w.excerpt == "" {
						start := max(0, i-min(80, w.Chars/4))
						w.excerpt = "…" + string(w.partial[start:min(len(w.partial), i+window)]) + "…"
					}
					w.partial = w.partial[:copy(w.partial, w.partial[6*window:])]
					continue
				}
				copy(w.partial[2*w.Chars:], w.partial[6*w.Chars:])
				w.partial = w.partial[:4*w.Chars]
				w.longLine = true
				w.clipped = true
			}
		}
		if i == len(p) {
			break
		}
		w.line()
		p = p[i+1:]
	}
	return n, nil
}

// matchLine keeps a literal lookup visible even in a single very long line.
func (w *Writer) matchLine(s string) string {
	i := strings.Index(s, w.Match)
	if i < 0 {
		return ""
	}
	prefix := strconv.Itoa(w.lineNo) + ": "
	budget := w.Chars - len(prefix)
	if utf8.RuneCountInString(s) > budget {
		before := min(80, max(0, (budget-utf8.RuneCountInString(w.Match)-2)/3))
		if utf8.RuneCountInString(s[:i]) > before {
			left := []rune(s[:i])
			s = "…" + string(left[len(left)-before:]) + s[i:]
		}
	}
	return clip(prefix+s, w.Chars, false)
}

func (w *Writer) line() {
	w.lineNo++
	raw := w.partial
	if w.Focus != nil {
		w.Focus.validate(raw)
	}
	w.partial = w.partial[:0]
	if w.Match != "" && w.excerpt == "" && !bytes.Contains(raw, []byte(w.Match)) {
		return
	}
	s := string(raw)
	if w.excerpt != "" {
		s = w.excerpt
		w.excerpt = ""
	}
	s = strings.ToValidUTF8(s, "�")
	if w.Match != "" {
		s = w.matchLine(s)
	}
	if w.Strip {
		s = strings.TrimRight(ansi.ReplaceAllString(s, ""), " \t\r")
		if s == "" && w.lastBlank {
			return
		}
		w.lastBlank = s == ""
	}
	if w.Compact && w.Match == "" {
		w.progress.add(s, w.Limits)
	}
	if w.Focus != nil {
		w.Focus.observe(w.lineNo, s, w.Limits)
	}
	w.remember(s)
	count := utf8.RuneCountInString(s) + 1
	if w.headChars < w.Chars+1 && len(w.head) < w.Lines {
		w.head = append(w.head, s)
		w.headChars += count
		if w.headChars > w.Chars+1 {
			w.clipped = true
		}
		return
	}
	// A line beyond the head is either kept in the tail or cut by the
	// omission marker, so the view is shorter than the input from here on.
	w.clipped = true
	w.tail = append(w.tail, s)
	w.tailChars += count
	for len(w.tail) > 1 && (len(w.tail) > w.Lines || w.tailChars > w.Chars+1) {
		old := w.tail[0]
		w.tail[0] = ""
		w.tail = w.tail[1:]
		w.tailChars -= utf8.RuneCountInString(old) + 1
		w.clipped = true
	}
}

func (w *Writer) remember(s string) {
	// Keep separate budgets so repeated warnings cannot evict a later fatal error.
	for rank, re := range []*lazyre.Regexp{critical, diagnostic, warning} {
		if w.used[rank] >= w.Chars || len(w.samples[rank]) >= w.Lines {
			continue
		}
		if re.MatchString(s) {
			w.samples[rank] = append(w.samples[rank], s)
			w.used[rank] += utf8.RuneCountInString(s) + 1
			return
		}
	}
}

func clip(s string, n int, end bool) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if end {
		return "…" + string(r[len(r)-n+1:])
	}
	return string(r[:n-1]) + "…"
}

// Clipped reports whether the output exceeded the limits and the text that
// Finish returns is incomplete.
func (w *Writer) Clipped() bool { return w.clipped }

// ErrLosslessCeiling reports an input too large for lossless retention.
var ErrLosslessCeiling = errors.New("output exceeds the lossless limit; the raw output was kept or the view must be narrowed")

// Finish consumes the writer. Limits include the omission marker.
func (w *Writer) Finish() string {
	if w.lossless {
		if w.lossOver {
			return ""
		}
		if w.Match == "" {
			return string(w.lossBody())
		}
		text, _ := w.matches.finish(w.Match, w.Limits)
		return text
	}
	// A writer can be finished without a single Write; clamp the same way
	// Write does so the window arithmetic below stays in range.
	if w.Chars < 1 {
		w.Chars = 1
	}
	if w.Lines < 1 {
		w.Lines = 1
	}
	if len(w.partial) > 0 {
		w.line()
	}
	if w.Compact && w.Match == "" && !w.longLine {
		w.progress.flush(w.Limits)
		if w.progress.used && !w.progress.overflow {
			return w.progress.output.String()
		}
	}
	if w.Match != "" && len(w.head) == 0 {
		return clip("No matching lines", w.Chars, false)
	}
	if !w.clipped && len(w.tail) == 0 && w.headChars <= w.Chars+1 {
		return strings.Join(w.head, "\n")
	}
	var important []string
	for _, group := range w.samples {
		important = append(important, group...)
	}
	all := append(w.head, w.tail...)
	if len(all) == 0 {
		return ""
	}
	if w.Lines == 1 || w.Chars < 8 {
		if len(important) > 0 {
			return clip(important[0], w.Chars, false)
		}
		return clip(all[0], w.Chars, false)
	}
	marker := "… omitted …"
	if w.Chars < 48 || w.Lines == 2 {
		marker = "…"
	}
	diag := ""
	if len(important) > 0 && w.Lines >= 3 && w.Chars >= 16 {
		diag = clip(strings.Join(important[:min(len(important), max(1, w.Lines/3))], "\n"), w.Chars/3, false)
	}
	center := marker
	if diag != "" {
		center += " " + diag
	}
	if w.Lines == 2 {
		if len(important) > 0 {
			return clip(important[0], w.Chars-2, false) + "\n…"
		}
		return clip(all[0], w.Chars/2-1, false) + "\n…" + clip(all[len(all)-1], w.Chars-w.Chars/2-1, true)
	}
	chars := w.Chars - utf8.RuneCountInString(center) - 2
	lines := w.Lines - 1 - strings.Count(center, "\n")
	h := min((lines+1)/2, (len(all)+1)/2)
	t := min(lines-h, max(1, len(all)-h))
	first := clip(strings.Join(all[:h], "\n"), (chars+1)/2, false)
	last := clip(strings.Join(all[len(all)-t:], "\n"), chars-utf8.RuneCountInString(first), true)
	return first + "\n" + center + "\n" + last
}

// WithError reserves the first line for the failure status.
func WithError(err error, text string, l Limits) string {
	if l.Chars < 1 {
		l.Chars = 1
	}
	if l.Lines < 1 {
		l.Lines = 1
	}
	status := clip(strings.ReplaceAll(err.Error(), "\n", " "), l.Chars, false)
	left := l.Chars - utf8.RuneCountInString(status) - 1
	if text == "" || l.Lines == 1 || left <= 0 {
		return status
	}
	lines := strings.Split(text, "\n")
	return status + "\n" + clip(strings.Join(lines[:min(len(lines), l.Lines-1)], "\n"), left, false)
}
