package analyze

import (
	"slices"
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// isMavenContinuation reports whether a line continues the error above it:
// javac's "symbol:" and "location:" notes.
func isMavenContinuation(line string) bool {
	t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "[ERROR]"))
	return strings.HasPrefix(t, "symbol:") || strings.HasPrefix(t, "location:")
}

// isMavenIndented reports whether a line is indented past Maven's own
// "[ERROR] " prefix.
func isMavenIndented(line string) bool {
	body := strings.TrimPrefix(line, "[ERROR]")
	return strings.HasPrefix(body, "  ") || strings.HasPrefix(body, "\t")
}

// planGradle recognizes Gradle and parses its compiler diagnostics. Gradle
// writes them as "  file:line: error: message" under the failed task, and
// prints "N errors" as the summary.
func planGradle(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "gradle" && baseName(argv[0]) != "gradlew" {
		return Plan{}, false
	}
	return Plan{Name: "gradle", Argv: argv, Reduce: reduceGradle}, true
}

// gradleError matches "  /path/App.java:3: error: message", the form the
// Java compiler plugin prints under the failed task.
var gradleError = lazyre.New(`^\s+(.+?):(\d+):\s+error:\s+(.*)$`)

// gradleSummary matches the "  2 errors" line the compiler plugin prints.
var gradleSummary = lazyre.New(`^\s+(\d+)\s+errors?\s*$`)

// gradleTask matches the "Execution failed for task ':compileJava'." line and
// the "What went wrong:" header, which name the task that failed.
var gradleTask = lazyre.New(`^\s*(Execution failed for task|\* What went wrong:)`)

// reduceGradle parses Gradle output. Every compiler error keeps its file,
// line, message and source excerpt; the caret under it is dropped. Failed
// tests keep their traces. The task that failed and the "N errors" summary are
// kept.
func reduceGradle(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "error:") && !strings.Contains(text, "What went wrong") {
		return Result{}
	}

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
	inFailedTest := false
	for _, line := range strings.Split(text, "\n") {
		if m := gradleError.FindStringSubmatch(line); m != nil {
			lineNo, _ := strconv.Atoi(m[2])
			d := diag{file: m[1], line: lineNo, sev: "error", msg: strings.TrimSpace(m[3])}
			closeBlock()
			at, inFailedTest = lineNo, false
			k := d.key()
			if s := index[k]; s != nil && s.extend(d) {
				owner = s
				continue
			}
			s := &foldSpan{d: d, first: lineNo, last: lineNo, count: 1}
			index[k] = s
			spans[len(out)] = s
			owner = s
			out = append(out, "")
			continue
		}
		t := strings.TrimSpace(line)
		if t == "" {
			inFailedTest = false
			continue
		}
		indented := line[0] == ' ' || line[0] == '\t'
		// A failed test's exception and stack trace are indented under it.
		if inFailedTest && indented {
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		inFailedTest = strings.HasSuffix(t, " FAILED") && !strings.HasPrefix(t, "> ")
		if inFailedTest {
			closeBlock()
			out = append(out, t)
			continue
		}
		// The source line, its caret and javac's symbol notes sit under an
		// error. Only the caret says nothing of its own.
		if owner != nil && indented && !gradleSummary.MatchString(line) {
			if strings.Trim(t, "^~") != "" {
				block = append(block, excerptLine{0, strings.TrimRight(line, " \t")})
			} else if n := len(block); n > 0 && block[n-1].num == 0 {
				// The line above the caret is the source at the error.
				block[n-1].num = at
			}
			continue
		}
		closeBlock()
		if gradleSummary.MatchString(line) {
			out = append(out, strings.TrimSpace(t))
			continue
		}
		// A skipped test and the test totals.
		if strings.HasSuffix(t, " SKIPPED") && !strings.HasPrefix(t, "> ") || strings.Contains(t, " tests completed, ") {
			out = append(out, t)
			continue
		}
		if gradleTask.MatchString(line) {
			out = append(out, strings.TrimSpace(line))
			continue
		}
		// Gradle's own advice and the build summary are kept.
		if strings.HasPrefix(t, "*") || strings.HasPrefix(t, "BUILD ") ||
			strings.HasPrefix(t, "> ") || strings.HasPrefix(t, "FAILURE:") {
			out = append(out, strings.TrimRight(line, " \t"))
			continue
		}
		if strings.HasPrefix(t, "Note:") || strings.HasPrefix(t, "warning:") {
			out = append(out, strings.TrimRight(line, " \t"))
		}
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

// planMaven recognizes Maven and parses its compiler diagnostics. Maven has no
// machine-readable stdout, so the text is parsed directly and the console
// output stays the recall source. Its [INFO] progress lines are noise; the
// [ERROR] lines are the result.
func planMaven(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "mvn" && baseName(argv[0]) != "mvnw" {
		return Plan{}, false
	}
	return Plan{Name: "maven", Argv: argv, Reduce: reduceMaven}, true
}

// mavenError matches "[ERROR] /path/File.java:[12,34] message", the position
// javac reports.
var mavenError = lazyre.New(`^\[ERROR\]\s+(.+?):\[(\d+),(\d+)\]\s+(.*)$`)

// mavenSummary matches the "2 errors" line javac prints.
var mavenSummary = lazyre.New(`^\[ERROR\]\s+\d+\s+errors?\s*$`)

// mavenSkipped matches a warning that counts skipped tests.
var mavenSkipped = lazyre.New(`^\[WARNING\].*\b(Skipped: [1-9]|Tests skipped)`)

// mavenNoPosition matches an [ERROR] line with no javac position: the goal
// that failed, the help footer, the advice.
var mavenNoPosition = lazyre.New(`^\[ERROR\]\s+(.*)$`)

// mavenSourceWarning matches a warning that names a source file, which is one
// the compiler wrote.
var mavenSourceWarning = lazyre.New(`^\[WARNING\]\s+.*\.(java|kt|scala|groovy):`)

// mavenWarningCount matches the "[INFO] 2 warnings" line that closes the
// compiler's warning block.
var mavenWarningCount = lazyre.New(`^\[INFO\]\s+\d+\s+warnings?\s*$`)

// mavenWarnings collects the warnings worth keeping: the compiler's, with the
// indented lines under each, and skipped test counts. Exact repeats fold into
// one entry. Every other warning line is only counted.
type mavenWarnings struct {
	inBlock bool // between "COMPILATION WARNING" and its count
	open    []string
	order   []string
	seen    map[string]int
	dropped int
}

// take reports whether the line is a warning, and records it.
func (w *mavenWarnings) take(t string) bool {
	body, ok := strings.CutPrefix(t, "[WARNING]")
	if !ok {
		w.close()
		if mavenWarningCount.MatchString(t) || !strings.HasPrefix(t, "[INFO] --") {
			w.inBlock = false
		}
		return false
	}
	text := strings.TrimSpace(body)
	indented := strings.HasPrefix(body, "   ") || strings.HasPrefix(body, " \t")
	switch {
	case text == "":
		w.close()
	case w.open != nil && (indented || strings.HasPrefix(text, "symbol:") || strings.HasPrefix(text, "location:")):
		w.open = append(w.open, t)
	default:
		w.close()
		header := strings.HasPrefix(text, "COMPILATION WARNING")
		if header || w.inBlock || mavenSourceWarning.MatchString(t) || mavenSkipped.MatchString(t) {
			w.open = []string{t}
			w.inBlock = w.inBlock || header
		} else {
			w.dropped++
		}
	}
	return true
}

func (w *mavenWarnings) close() {
	if w.open == nil {
		return
	}
	k := strings.Join(w.open, "\n")
	if w.seen == nil {
		w.seen = map[string]int{}
	}
	if w.seen[k] == 0 {
		w.order = append(w.order, k)
	}
	w.seen[k]++
	w.open = nil
}

// lines renders the kept warnings and the count of the others.
func (w *mavenWarnings) lines() []string {
	w.close()
	var out []string
	for _, k := range w.order {
		if n := w.seen[k]; n > 1 {
			first, rest, more := strings.Cut(k, "\n")
			k = first + "  (×" + strconv.Itoa(n) + ")"
			if more {
				k += "\n" + rest
			}
		}
		out = append(out, k)
	}
	if w.dropped > 0 {
		out = append(out, "["+strconv.Itoa(w.dropped)+" other Maven warning lines omitted]")
	}
	return out
}

// reduceMaven parses Maven output. Every compiler error keeps its file, line,
// column and message. Maven repeats each error twice — once under
// "COMPILATION ERROR" and once under the failed goal — so repeats fold into
// one line with a count. [INFO] progress is dropped; every other [ERROR] line
// is kept, because it explains why the build stopped. Compiler warnings are
// kept too, and the other warning lines are counted.
func reduceMaven(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "[ERROR]") {
		return Result{}
	}

	var out []string
	index := map[string]*foldSpan{}
	pointers := map[string]int{}
	// seenBlock guards against Maven's repetition of the whole error block:
	// it prints the errors once under "COMPILATION ERROR" and again under
	// the failed goal.
	seenBlock := false
	// The pending error collects its continuation lines (symbol/location)
	// before it is folded, so errors that share a message but name different
	// symbols or locations stay distinct and never lose their notes.
	type pending struct {
		file, msg string
		line, col int
		notes     []string
		active    bool
	}
	var cur pending
	var warnings mavenWarnings
	flush := func() {
		if !cur.active {
			return
		}
		cur.active = false
		d := diag{file: cur.file, line: cur.line, col: cur.col, sev: "error", msg: cur.msg}
		note := strings.Join(cur.notes, "\n      ")
		k := d.key() + "\x00" + strconv.Itoa(cur.col) + "\x00" + note
		if s := index[k]; s != nil && s.extend(d) {
			out[pointers[k]] = s.render()
			return
		}
		s := &foldSpan{d: d, first: cur.line, last: cur.line, count: 1, note: note}
		index[k] = s
		pointers[k] = len(out)
		out = append(out, s.render())
	}

	for _, line := range strings.Split(text, "\n") {
		if m := mavenError.FindStringSubmatch(line); m != nil {
			flush()
			lineNo, _ := strconv.Atoi(m[2])
			col, _ := strconv.Atoi(m[3])
			cur = pending{file: m[1], line: lineNo, col: col, msg: strings.TrimSpace(m[4]), active: true}
			continue
		}
		t := strings.TrimSpace(line)
		if warnings.take(t) {
			flush()
			continue
		}
		// A continuation line ("  symbol: variable y", "required: int", or
		// the same line repeated under the failed goal as "[ERROR]   …")
		// belongs to the error above it, so it is part of what folds.
		if cur.active && t != "" && (isMavenContinuation(t) || isMavenIndented(line)) {
			body := strings.TrimSpace(strings.TrimPrefix(t, "[ERROR]"))
			if body != "" && !slices.Contains(cur.notes, body) {
				cur.notes = append(cur.notes, body)
			}
			continue
		}
		if t == "" {
			continue
		}
		flush()
		if mavenSummary.MatchString(t) {
			out = append(out, strings.TrimSpace(strings.TrimPrefix(t, "[ERROR]")))
			continue
		}
		// The "COMPILATION ERROR" header starts the error block; the same
		// errors are repeated under the failed goal, so the second copy is
		// dropped.
		if strings.Contains(t, "COMPILATION ERROR") {
			if seenBlock {
				continue
			}
			seenBlock = true
			out = append(out, "compilation failed")
			continue
		}
		if m := mavenNoPosition.FindStringSubmatch(t); m != nil {
			body := strings.TrimSpace(m[1])
			// The advice footer and the bare "[ERROR]" spacer are noise; the
			// goal that failed is not.
			if body == "" || strings.HasPrefix(body, "To see the full stack trace") ||
				strings.HasPrefix(body, "Re-run Maven using") ||
				strings.HasPrefix(body, "For more information about this error") ||
				strings.HasPrefix(body, "-> [Help") ||
				strings.HasPrefix(body, "[Help") {
				continue
			}
			// The goal that failed is where Maven repeats the error block;
			// the errors themselves are already listed above.
			if strings.HasPrefix(body, "Failed to execute goal") {
				out = append(out, body)
				seenBlock = true
				continue
			}
			out = append(out, body)
			continue
		}
		if t == "[INFO] BUILD FAILURE" || t == "[INFO] BUILD SUCCESS" {
			out = append(out, strings.TrimPrefix(t, "[INFO] "))
			continue
		}
		// [INFO] progress is noise, and a bare "[ERROR]" is
		// the blank spacer Maven puts between paragraphs.
		if strings.HasPrefix(t, "[INFO]") || t == "[ERROR]" {
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	flush()
	out = append(out, warnings.lines()...)
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.TrimRight(strings.Join(out, "\n"), "\n"), Cut: true}
}
