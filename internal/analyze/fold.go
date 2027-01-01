package analyze

import (
	"fmt"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// diag is one diagnostic before repeats are folded in.
type diag struct {
	file string
	line int
	col  int
	sev  string // "error", "warning", "note"
	code string // "TS2322", "CS0029", "SC2034", "" when the tool has none
	msg  string
}

// key identifies repeated occurrences of the same problem: the same file,
// severity, code and message. Two occurrences on different lines fold into one,
// naming the line range and the count.
func (d diag) key() string {
	return d.file + "\x00" + d.sev + "\x00" + d.code + "\x00" + d.msg
}

// format renders a diagnostic from its folded span. first and last are the
// first and last line numbers seen; when they differ the range is shown, and a
// count is appended whenever the diagnostic repeated.
func (d diag) format(first, last, count int) string {
	loc := fmt.Sprintf("%s:%d", d.file, first)
	switch {
	case count == 1 && d.col > 0:
		loc = fmt.Sprintf("%s:%d:%d", d.file, first, d.col)
	case count == 1:
		loc = fmt.Sprintf("%s:%d", d.file, first)
	case first != last:
		loc = fmt.Sprintf("%s:%d-%d", d.file, first, last)
	case d.col > 0:
		loc = fmt.Sprintf("%s:%d:%d", d.file, first, d.col)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "  %s: %s", loc, d.sev)
	if d.code != "" {
		fmt.Fprintf(&b, " %s", d.code)
	}
	fmt.Fprintf(&b, ": %s", d.msg)
	if count > 1 {
		fmt.Fprintf(&b, "  (×%d)", count)
		if d.col > 0 && first != last {
			fmt.Fprintf(&b, " [col %d]", d.col)
		}
	}
	return b.String()
}

// foldSpan tracks one folded diagnostic: its shape and the line span it
// covers. note and note2 hold continuation lines that belong to the
// diagnostic, such as a symbol's location.
type foldSpan struct {
	d     diag
	first int
	last  int
	count int
	step  int
	note  string
	note2 string
	src   excerpts
}

// extend accepts only exact progressions. A gap starts another group
// unless the renderer explicitly includes a regular line step.
func (s *foldSpan) extend(d diag) bool {
	if d.col != s.d.col || d.line < s.last {
		return false
	}
	delta := d.line - s.last
	if s.count > 1 && delta != s.step {
		return false
	}
	s.step = delta
	s.count++
	s.last = d.line
	return true
}

// render formats the span.
func (s *foldSpan) render() string {
	out := s.d.format(s.first, s.last, s.count)
	if s.step > 1 {
		out += fmt.Sprintf(" [step %d]", s.step)
	}
	if s.note != "" {
		out += "\n      " + s.note
	}
	if s.note2 != "" {
		out += "\n      " + s.note2
	}
	return out + s.src.under(s.count, s.d.sev)
}

// continued reports whether the diagnostic followed by rest has an indented
// line of its own. skip passes lines the reducer places elsewhere, such as
// source excerpts. Such a diagnostic is not folded: its line is kept where it
// appears, and folding the header away would leave it under another one.
func continued(rest []string, isDiag, skip func(string) bool) bool {
	for _, line := range rest {
		if isDiag(line) {
			return false
		}
		if strings.TrimSpace(line) == "" || skip != nil && skip(line) {
			continue
		}
		return line[0] == ' ' || line[0] == '\t'
	}
	return false
}

// caretLine matches the art that points into a source line.
var caretLine = lazyre.New(`^\s*\^[~^]*\s*$`)

// gutterEchoes rewrites the echo a compiler prints without a gutter, an
// indented source line with a caret under it, into the "N |source" form, so it
// is placed with its diagnostic like any other excerpt.
func gutterEchoes(lines []string, parse func(string) (diag, bool)) {
	for i := 0; i+2 < len(lines); i++ {
		d, ok := parse(lines[i])
		echo := lines[i+1]
		if !ok || strings.TrimSpace(echo) == "" || echo[0] != ' ' && echo[0] != '\t' || !caretLine.MatchString(lines[i+2]) {
			continue
		}
		lines[i+1] = strconv.Itoa(d.line) + " |" + echo
		lines[i+2] = "|^"
	}
}

// foldSpec configures foldLines for one tool's output.
type foldSpec struct {
	// parse returns the diagnostic on a line, or ok=false when the line is not
	// a diagnostic for this tool.
	parse func(line string) (diag, bool)
	// noise reports a line that is provably non-diagnostic for this tool (a
	// compiler source echo, a caret-art line, a bare rule) and can be dropped.
	noise func(line string) bool
	// excerpt reports a source line or label printed under a diagnostic. A
	// zero excerptLine is underline art that says nothing of its own.
	excerpt func(line string) (excerptLine, bool)
}

// groupSpec configures reduceGroupedByFile: a tool that prints a bare file path
// and then its findings, each carrying only a line number.
type groupSpec struct {
	// header marks the bare file path line that heads a block of findings.
	header *lazyre.Regexp
	// parse returns the finding on a line, given the file from the header.
	parse func(line, file string) (diag, bool)
}

// reduceGroupedByFile reduces a tool that prints a bare file path and then its
// findings ("  12:3  error  message"). Each finding inherits the file from the
// most recent header, and identical findings fold into one line naming the line
// range and the count. The header lines are dropped, because a folded finding
// names the file itself; every other non-blank line (the run summary) is kept.
// A file header with no findings under it is dropped too.
//
// The header shape is only a heuristic (a tool accepts a file whose extension
// its own allow-list does not name), so a line that is neither a header nor a
// finding ends the current block: it is kept verbatim and the current file is
// cleared. A finding then carries no file and the spec's parse must reject it,
// leaving it verbatim under the header it really belongs to. This is what stops
// an unrecognized header from letting its findings inherit the *previous*
// file's name — a wrong path the reader cannot tell from a right one.
func reduceGroupedByFile(raw []byte, spec groupSpec) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	// The gate walks the text the same way the reduction does, tracking the
	// current file, so a finding that is only valid under a file header is
	// recognized. A foreign output with no header produces no finding.
	saw := false
	gateFile := ""
	for _, line := range strings.Split(text, "\n") {
		if spec.header != nil && spec.header.MatchString(line) {
			gateFile = strings.TrimSpace(line)
			continue
		}
		if _, ok := spec.parse(line, gateFile); ok {
			saw = true
			break
		}
		if strings.TrimSpace(line) != "" {
			gateFile = ""
		}
	}
	if !saw {
		return Result{}
	}
	var out []string
	index := map[string]*foldSpan{}
	pointers := map[string]int{}
	current := ""

	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if spec.header != nil && spec.header.MatchString(line) {
			current = strings.TrimSpace(line)
			continue
		}
		d, ok := spec.parse(line, current)
		if !ok {
			if strings.TrimSpace(line) == "" {
				continue
			}
			// Neither a header nor a finding under the current file: keep the
			// line and end the block, so the next finding never inherits a
			// file it does not belong to.
			current = ""
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		k := d.key()
		if s := index[k]; s != nil && s.extend(d) {
			out[pointers[k]] = s.render()
			continue
		}
		s := &foldSpan{d: d, first: d.line, last: d.line, count: 1}
		index[k] = s
		pointers[k] = len(out)
		out = append(out, s.render())
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.TrimRight(strings.Join(out, "\n"), "\n"), Cut: true}
}

// foldLines reduces one tool's output: every parsed diagnostic keeps a line,
// repeats fold into one line naming the range and count, and every other
// non-blank line is kept verbatim (a linker error, a summary, a project-level
// failure). Nothing but provable noise is dropped.
func foldLines(raw []byte, spec foldSpec) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	var out []string
	index := map[string]*foldSpan{}
	spans := map[int]*foldSpan{} // by position in out, rendered at the end
	// owner and block collect the lines under the current diagnostic.
	var owner *foldSpan
	var block []excerptLine
	at := 0
	closeBlock := func() {
		if owner != nil {
			owner.src.add(at, block)
		}
		owner, block = nil, nil
	}
	lines := strings.Split(text, "\n")
	if spec.excerpt != nil {
		gutterEchoes(lines, spec.parse)
	}
	isDiag := func(line string) bool {
		_, ok := spec.parse(line)
		return ok
	}
	placed := func(line string) bool {
		if spec.excerpt != nil {
			if _, ok := spec.excerpt(line); ok {
				return true
			}
		}
		return spec.noise != nil && spec.noise(line)
	}
	for i, line := range lines {
		d, ok := spec.parse(line)
		if !ok {
			if owner != nil && spec.excerpt != nil {
				if x, isSource := spec.excerpt(line); isSource {
					if x != (excerptLine{}) {
						block = append(block, x)
					}
					continue
				}
			}
			if spec.noise != nil && spec.noise(line) {
				continue
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			closeBlock()
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		closeBlock()
		at = d.line
		k := d.key()
		alone := continued(lines[i+1:], isDiag, placed)
		if s := index[k]; !alone && s != nil && s.extend(d) {
			owner = s
			continue
		}
		s := &foldSpan{d: d, first: d.line, last: d.line, count: 1}
		if !alone {
			index[k] = s
		}
		spans[len(out)] = s
		owner = s
		out = append(out, "")
	}
	closeBlock()
	for i, s := range spans {
		out[i] = s.render()
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.TrimRight(strings.Join(out, "\n"), "\n"), Cut: true}
}
