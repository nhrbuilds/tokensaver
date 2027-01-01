package analyze

import (
	"strconv"
	"strings"
	"tokensaver/internal/lazyre"
)

// planSwift recognizes "swift build" and parses the compiler's own text. No
// flag is injected: swift's diagnostics already carry every finding, and the
// console output stays the recall source. The shipped swift-build filter caps
// at max_lines = 40, which on a build with many errors keeps only the first
// few; this analyzer keeps every one.
func planSwift(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "swift" {
		return Plan{}, false
	}
	// Only "build" runs the compiler; "run", "test" and "package" have their
	// own output and are left to the generic path.
	if !hasSub(argv, 1, "build") {
		return Plan{}, false
	}
	return Plan{Name: "swift", Argv: argv, Reduce: reduceSwift}, true
}

// swiftDiag matches a swift diagnostic header:
// "/path/File.swift:12:5: error: message" and the warning form.
var swiftDiag = lazyre.New(`(?m)^(.+?\.swift):(\d+):(\d+): (error|warning|note): (.*)$`)

// swiftProgress matches swiftpm's progress lines: "[3/7] Compiling App main.swift",
// "Building for debugging...", "Build complete! (1.18s)".
var swiftProgress = lazyre.New(`(?m)^\[\d+/\d+\] (?:` +
	`(?:Compiling|Emitting module|Merging module) \S+(?: \S+\.\w+)?` +
	`|Compiling \S+ \S+\.\w+.*\.\w+` +
	`|(?:Linking|Applying|Copying) \S+` +
	`|Write (?:sources|swift-version\S*|Objects\.LinkFileList)` +
	`|Wrapping AST for \S+ for debugging` +
	`|Planning build)\s*$`)

// swiftBuildBanner matches the lines that frame a build, which carry no
// diagnostic: "Building for debugging…", "Build complete! …", "Compiling …".
var swiftBuildBanner = lazyre.New(`(?m)^(Building for (debugging|production)(\.\.\.|…)$|Build complete!( \([\d.]+ ?s\))?$)`)

// swiftLabel matches a label in the art: "   |     `- error: …".
var swiftLabel = lazyre.New("^\\s*\\|[\\s|^~]*(?:[`|]- )?(?:(?:error|warning): )?(.*)$")

// swiftExcerpt reads a source line or a label under a diagnostic. A label that
// repeats the header's message, or is only art, says nothing new.
func swiftExcerpt(line, msg string) (excerptLine, bool) {
	if m := ccGutter.FindStringSubmatch(line); m != nil && m[1] != "" {
		return ccExcerpt(line)
	}
	m := swiftLabel.FindStringSubmatch(line)
	if m == nil {
		return excerptLine{}, false
	}
	label := strings.TrimSpace(m[1])
	if strings.Trim(label, "^~-`_+ ") == "" || label == msg {
		return excerptLine{}, true
	}
	return excerptLine{0, "| " + label}, true
}

// swiftInlineNote matches the note swift prints inside the caret art under a
// diagnostic: "   |     `- note: add missing case: '.blue'". The note carries
// the fix the reader needs and its own caret line, so it is folded as a note
// diagnostic keyed to the same location as the error above it; the caret art
// itself is still dropped.
var swiftInlineNote = lazyre.New("^\\s*\\|\\s*`- note: (.*)$")

// reduceSwift parses swift build output. Every error and warning keeps its
// file:line:col, severity and message, and every diagnostic keeps the fix note
// swift prints under it ("`- note: add missing case: '.blue'"); identical
// diagnostics fold into one line naming the line range and the count. The
// echoed source lines stay under their diagnostic; the caret art and swiftpm's
// progress lines are dropped. Every other line —
// a linker error, the build banner — is kept.
func reduceSwift(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !swiftDiag.MatchString(text) && !strings.Contains(text, "error:") {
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
	// lastKey is the diagnostic the next inline note belongs to.
	lastKey := ""

	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	for i, line := range lines {
		if m := swiftInlineNote.FindStringSubmatch(line); m != nil {
			// The note explains how to fix the diagnostic above it. It is
			// attached to that diagnostic, never dropped.
			// The same diagnostic repeats with the same note, so the first
			// note is kept and later copies add nothing: the folded line's
			// count already says how many times the diagnostic occurred.
			if s := index[lastKey]; s != nil && s.note2 == "" {
				s.note2 = "note: " + strings.TrimSpace(m[1])
			}
			continue
		}
		d, ok := swiftParse(line)
		if !ok {
			if owner != nil {
				if x, isSource := swiftExcerpt(line, owner.d.msg); isSource {
					if x != (excerptLine{}) {
						block = append(block, x)
					}
					continue
				}
			}
			if swiftProgress.MatchString(line) || swiftBuildBanner.MatchString(line) {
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
		// The next line that is neither art nor a source echo.
		alone := continued(lines[i+1:], swiftDiag.MatchString, func(next string) bool {
			_, ok := swiftExcerpt(next, d.msg)
			return ok || swiftInlineNote.MatchString(next) || swiftProgress.MatchString(next)
		})
		if s := index[k]; !alone && s != nil && s.extend(d) {
			owner, lastKey = s, k
			continue
		}
		s := &foldSpan{d: d, first: d.line, last: d.line, count: 1}
		index[k] = s
		spans[len(out)] = s
		out = append(out, "")
		owner, lastKey = s, k
	}
	closeBlock()
	for i, s := range spans {
		out[i] = s.render()
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// swiftParse returns the diagnostic on a swift compiler line.
func swiftParse(line string) (diag, bool) {
	m := swiftDiag.FindStringSubmatch(line)
	if m == nil {
		return diag{}, false
	}
	lineNo, _ := strconv.Atoi(m[2])
	col, _ := strconv.Atoi(m[3])
	return diag{file: m[1], line: lineNo, col: col, sev: m[4], msg: m[5]}, true
}
