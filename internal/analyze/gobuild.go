package analyze

import (
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planGoBuild recognizes "go build" and "go vet" and parses their text
// diagnostics. No flag is injected: the go tool's own text already carries
// every diagnostic, and the go command has no machine-readable build form, so
// the console output stays both the parsed source and the recall source.
//
// "go test" is claimed by the go test analyzer, which is more precise because
// it reads the event stream.
func planGoBuild(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "go" || len(argv) < 2 {
		return Plan{}, false
	}
	switch argv[1] {
	case "build":
		return Plan{Name: "go-build", Argv: argv, Reduce: reduceGoBuild}, true
	case "vet":
		return Plan{Name: "go-vet", Argv: argv, Reduce: reduceGoVet}, true
	}
	return Plan{}, false
}

// goDiag matches a go tool diagnostic: "file.go:12:5: message". The file path
// may contain a colon on a system that allows it, so the capture is anchored
// on the ":line:col:" delimiter rather than stopped at the first colon.
//
// The (?m) flag is required: the pattern is matched against the whole output,
// and without it "^" and "$" anchor to the start and end of the entire text
// rather than to a line, so a multi-line build log would never match.
var goDiag = lazyre.New(`(?m)^(.+?):(\d+):(\d+): (.+)$`)

// goVetPrefixed matches vet's own prefix on a compiler error it re-reports:
// "vet: a.go:12:5: message".
var goVetPrefixed = lazyre.New(`^vet: (.+)$`)

// goPackageHeader matches the "# example.com/pkg" line that heads a package's
// diagnostics, including vet's bracketed "# [example.com/pkg]" form.
var goPackageHeader = lazyre.New(`^# \S+`)

// reduceGoBuild parses "go build" output into every distinct diagnostic plus
// a count. The go compiler stops after ten errors per package and says so;
// that line is kept, because it tells the reader the list is partial.
//
// A diagnostic that repeats with an identical message in one file of one
// package collapses into one line whose location spans every repetition.
func reduceGoBuild(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	if !goDiag.MatchString(text) {
		return Result{}
	}
	return reduceGoDiags(text)
}

// reduceGoVet parses "go vet" output. vet prints two shapes: a compiler error
// it re-reports with a "vet: " prefix, and its own findings, which carry no
// prefix. Both are diagnostics and both are kept.
func reduceGoVet(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(strings.ReplaceAll(string(raw), "\r\n", "\n"), "")
	if !goDiag.MatchString(text) && !strings.Contains(text, "vet: ") {
		return Result{}
	}
	return reduceGoDiags(text)
}

// goDiagLine is one parsed go tool diagnostic.
type goDiagLine struct {
	file string
	line int
	col  int
	msg  string
}

// goSpan is one folded go diagnostic: its shape and the line span it covers.
type goSpan struct {
	d     goDiagLine
	first int
	last  int
	count int
	under string // the indented lines printed below it
}

// reduceGoDiags is the shared reducer. It keeps the go tool's own diagnostic
// shape — "file.go:line:col: message", with no severity word, because the go
// tool prints none — so the reduction reads exactly like the output it
// replaces. Adding a severity the tool never printed would make the result
// larger than the raw output, which is the one thing a reduction must never
// be.
//
// A diagnostic that repeats with an identical message in the same file folds
// into one line naming the line range and the count. Folding stops at each
// package header, so a diagnostic stays under the package that reported it.
// Every other non-blank line is kept verbatim, including the headers and the
// compiler's "too many errors" notice, which tells the reader the list is
// partial. A view no smaller than the input is refused.
func reduceGoDiags(text string) Result {
	var out []string
	index := map[string]*goSpan{}
	pointers := map[string]int{}

	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		d, ok := parseGoDiag(line)
		if !ok {
			if goPackageHeader.MatchString(line) {
				clear(index)
			}
			if strings.TrimSpace(line) == "" {
				continue
			}
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		// "have"/"want" and "other declaration" lines are indented under
		// their diagnostic and are part of it, position or not.
		under := ""
		for i+1 < len(lines) && goContinuation(lines[i+1]) {
			i++
			under += "\n" + strings.TrimRight(lines[i], " \t")
		}
		k := d.file + "\x00" + d.msg + under
		if s := index[k]; s != nil && d.col == s.d.col && d.line >= s.last && (s.count == 1 || d.line-s.last == (s.last-s.first)/(s.count-1)) {
			s.count++
			if d.line > s.last {
				s.last = d.line
			}
			if d.line < s.first {
				s.first = d.line
			}
			out[pointers[k]] = renderGoSpan(s)
			continue
		}
		s := &goSpan{d: d, first: d.line, last: d.line, count: 1, under: under}
		index[k] = s
		pointers[k] = len(out)
		out = append(out, renderGoSpan(s))
	}
	view := strings.TrimRight(strings.Join(out, "\n"), "\n")
	if view == "" || len(view) >= len(strings.TrimRight(text, "\n")) {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}

// parseGoDiag returns the diagnostic on a go tool line. vet's "vet: " prefix
// is stripped so the location reads the same way in both shapes.
func parseGoDiag(line string) (goDiagLine, bool) {
	if m := goVetPrefixed.FindStringSubmatch(line); m != nil {
		line = m[1]
	}
	m := goDiag.FindStringSubmatch(line)
	if m == nil {
		return goDiagLine{}, false
	}
	lineNo, _ := strconv.Atoi(m[2])
	col, _ := strconv.Atoi(m[3])
	return goDiagLine{file: m[1], line: lineNo, col: col, msg: m[4]}, true
}

// renderGoSpan formats one folded diagnostic in the go tool's own shape.
func renderGoSpan(s *goSpan) string {
	loc := s.d.file + ":" + strconv.Itoa(s.first)
	switch {
	case s.count == 1 && s.d.col > 0:
		loc = s.d.file + ":" + strconv.Itoa(s.first) + ":" + strconv.Itoa(s.d.col)
	case s.count == 1:
		loc = s.d.file + ":" + strconv.Itoa(s.first)
	case s.first != s.last:
		loc = s.d.file + ":" + strconv.Itoa(s.first) + "-" + strconv.Itoa(s.last)
	case s.d.col > 0:
		loc = s.d.file + ":" + strconv.Itoa(s.first) + ":" + strconv.Itoa(s.d.col)
	}
	out := loc + ": " + s.d.msg
	if s.count > 1 {
		out += "  (×" + strconv.Itoa(s.count) + ")"
		if s.d.col > 0 && s.first != s.last {
			out += " [col " + strconv.Itoa(s.d.col) + "]"
		}
		if step := (s.last - s.first) / (s.count - 1); step > 1 {
			out += " [step " + strconv.Itoa(step) + "]"
		}
	}
	return out + s.under
}

// goContinuation reports whether a line is indented under the one above.
func goContinuation(line string) bool {
	return strings.TrimSpace(line) != "" && (line[0] == ' ' || line[0] == '\t')
}
