package analyze

import (
	"fmt"
	"slices"
	"strings"
	"tokensaver/internal/guard"
	"tokensaver/internal/lazyre"
)

// planCargo identifies a cargo subcommand worth reducing. "cargo test" keeps
// its per-test structure; a build subcommand keeps its diagnostics. Both are
// parsed as text: cargo's --message-format=json interleaves stdout and stderr,
// so the stream does not reconstruct the console output byte for byte, and the
// console output is therefore what recall must hold.
func planCargo(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "cargo" {
		return Plan{}, false
	}
	if len(argv) < 2 {
		return Plan{}, false
	}
	switch argv[1] {
	case "test":
		return Plan{Name: "cargo-test", Argv: argv, Reduce: reduceCargoTest}, true
	case "build", "check", "clippy":
		// A JSON message format the user asked for is theirs; leave it alone.
		if hasFlag(argv, "--message-format") {
			return Plan{}, false
		}
		return Plan{Name: "cargo-build", Argv: argv, Reduce: reduceCargoBuild}, true
	}
	return Plan{}, false
}

// cargoDiag matches a rustc diagnostic header: "error[E0308]: msg" or
// "warning: msg".
var cargoDiag = lazyre.New(`^(error|warning)(\[[^\]]+\])?: (.*)$`)

// cargoLoc matches the " --> src/lib.rs:1:27" location line that follows a
// diagnostic header.
var cargoLoc = lazyre.New(`^\s*--> (.+)$`)

// reduceCargoBuild parses rustc diagnostics from a cargo build. Each distinct
// (level, code, message) keeps its first location in full; a message that
// repeats collapses to one line with a count, so a warning storm is one line
// per distinct problem without losing which kinds occurred. Non-diagnostic
// lines that explain the build outcome ("error: could not compile …", the
// "Compiling …" progress) are kept.
func reduceCargoBuild(raw []byte) Result {
	// A carriage return left inside a header would overwrite it on screen.
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")

	// A variant is one explanation of an error and the places it applies to.
	type variant struct {
		key      string
		locs     []string
		locsSeen map[string]bool // same locations, without a linear scan each time
		detail   []cargoNote
		primary  string // source line of the first location
		count    int
	}
	type entry struct {
		level    string
		code     string
		msg      string
		variants []*variant
		bySig    map[string]*variant // same variants, looked up in constant time
		bare     map[string]bool     // explanations, ignoring source echoes
		count    int
	}
	var order []*entry
	index := map[string]*entry{}
	var plain []string
	sawCargo := false

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if m := cargoDiag.FindStringSubmatch(line); m != nil {
			sawCargo = true
			code := m[2]
			if code != "" {
				code = code[1 : len(code)-1] // strip the brackets
			}
			// rustc separates diagnostics with an empty line. A blank line
			// inside a message is padded, so it does not end the block.
			start := i + 1
			for i+1 < len(lines) && lines[i+1] != "" && !cargoDiag.MatchString(lines[i+1]) {
				i++
			}
			block := lines[start : i+1]
			// The first "-->" line is the location. Any lines before it
			// continue the message.
			loc, primary := "", ""
			var detail []cargoNote
			for n, l := range block {
				lm := cargoLoc.FindStringSubmatch(l)
				if lm == nil {
					continue
				}
				loc = strings.TrimSpace(lm[1])
				if parts := strings.Split(loc, ":"); len(parts) >= 3 {
					primary = parts[len(parts)-2]
				}
				for _, more := range block[:n] {
					// An echoed or message line that reads as a failure
					// stays whole, so the view still shows it.
					if t := strings.TrimSpace(more); t != "" {
						detail = append(detail, cargoNote{"", t})
					}
				}
				block = block[n+1:]
				break
			}
			detail = append(detail, cargoDetail(block)...)
			// Errors with one message share a header. Each distinct
			// explanation keeps its own locations under it. A label on the
			// error's own line may move with the location.
			var sig, bare strings.Builder
			for _, d := range detail {
				at := d.line
				if at == primary {
					at = "@"
				}
				sig.WriteString(at + " " + d.text + "\x00")
				if !d.source() {
					bare.WriteString(at + " " + d.text + "\x00")
				}
			}
			key := m[1] + "\x00" + code + "\x00" + m[3]
			e := index[key]
			if e == nil {
				e = &entry{level: m[1], code: code, msg: m[3]}
				e.bare = map[string]bool{}
				index[key] = e
				order = append(order, e)
			}
			e.count++
			e.bare[bare.String()] = true
			sigKey := sig.String()
			v := e.bySig[sigKey]
			if v == nil {
				v = &variant{key: sigKey, detail: detail, primary: primary}
				if e.bySig == nil {
					e.bySig = map[string]*variant{}
				}
				e.bySig[sigKey] = v
				e.variants = append(e.variants, v)
			}
			v.count++
			// Every distinct location is kept, in first-seen order: a
			// hundred copies of one error name a hundred places.
			if loc != "" && !v.locsSeen[loc] {
				if v.locsSeen == nil {
					v.locsSeen = map[string]bool{}
				}
				v.locsSeen[loc] = true
				v.locs = append(v.locs, loc)
			}
			continue
		}
		// Cargo's own status lines carry no diagnosis. One that names a
		// crate such as quick-error reads as a failure and is kept.
		if cargoStatus.MatchString(line) && !guard.HasDiagnostic([]byte(line)) {
			continue
		}
		t := strings.TrimSpace(line)
		if t != "" {
			plain = append(plain, strings.TrimRight(line, " \t"))
		}
	}

	if !sawCargo {
		return Result{}
	}

	var b strings.Builder
	for _, e := range order {
		label := e.level
		if e.code != "" {
			label += "[" + e.code + "]"
		}
		fmt.Fprintf(&b, "  %s: %s", label, e.msg)
		var summary []string
		if e.count > 1 {
			summary = append(summary, fmt.Sprintf("(×%d)", e.count))
		}
		// Every distinct error location and explanation is named: folding
		// drops the repetition, never a place the error occurred. A warning
		// storm names the first locations, explains the first and counts
		// the rest: warnings do not break the build.
		variants := e.variants
		if e.level == "warning" {
			var locs []string
			seen := false // a line the guard counts must not be folded away
			for _, v := range variants {
				for _, loc := range v.locs {
					locs = append(locs, loc)
					seen = seen || guard.HasDiagnostic([]byte("--> "+loc))
				}
				for _, d := range v.detail {
					seen = seen || guard.HasDiagnostic([]byte(d.text))
				}
			}
			// Differing explanations stay apart: one site's suggested fix
			// would read as the fix for all.
			if len(locs) > 3 && !seen && len(e.bare) == 1 {
				summary = append(summary, fmt.Sprintf("(%s, +%d more)", strings.Join(locs[:3], ", "), len(locs)-3))
				first := *variants[0]
				first.locs, first.count = nil, e.count
				// Echoes that differ between the sites are counted.
				if len(variants) > 1 {
					first.detail = slices.DeleteFunc(slices.Clone(first.detail), cargoNote.source)
					first.detail = append(first.detail, cargoNote{"", fmt.Sprintf("[%d source excerpts omitted]", e.count)})
				}
				variants = []*variant{&first}
			}
		}
		b.WriteByte('\n')
		if len(summary) > 0 {
			fmt.Fprintf(&b, "    %s\n", strings.Join(summary, "  "))
		}
		for _, v := range variants {
			indent := "    "
			for _, loc := range v.locs {
				fmt.Fprintf(&b, "    --> %s\n", loc)
			}
			if len(variants) > 1 {
				indent = "      "
			}
			for _, d := range v.detail {
				// A shared explanation's own line numbers are in the
				// locations above.
				shared := v.count > 1 && d.line == v.primary
				switch {
				case d.source() && shared:
					fmt.Fprintf(&b, "%s@ %s\n", indent, d.text)
				case d.source():
					fmt.Fprintf(&b, "%s%s %s\n", indent, d.line, d.text)
				case d.line == "" || shared:
					fmt.Fprintf(&b, "%s%s\n", indent, d.text)
				default:
					fmt.Fprintf(&b, "%s%s: %s\n", indent, d.line, d.text)
				}
			}
		}
	}
	if len(plain) > 0 {
		b.WriteByte('\n')
		for _, l := range plain {
			b.WriteString(l)
			b.WriteByte('\n')
		}
	}
	text := strings.TrimRight(b.String(), "\n")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	return Result{Text: text, Cut: true}
}

// cargoNote is one explanatory line of a diagnostic. line is the source line
// it refers to, or empty.
type cargoNote struct{ line, text string }

// source reports an echo of existing code, whose text starts at the gutter.
func (n cargoNote) source() bool { return n.line != "" && strings.HasPrefix(n.text, "|") }

// cargoGutter splits "12 | code" and "   |   ^^^ label".
var cargoGutter = lazyre.New(`^\s*(\d*)\s*\|(.*)$`)

// cargoArt matches the columns before a label: margin pipes and underline
// runs. A run holds a caret or dash, or repeats a suggestion mark, so a label
// such as "_ => x" or "-1 is out of range" keeps its first characters.
var cargoArt = lazyre.New(`^\s*(?:\|(?:\s+|$))*(?:(?:\|?[_/\\]*[\^-][\^_/\\-]*|\+{2,}|~{2,})(?:\s+(?:\|\s+)*|$))*`)

// cargoDetail keeps what explains a diagnostic: span labels with the line
// they point at, note locations, suggested code and the echo of existing
// source. Only the underline art is dropped; an unknown line is kept.
func cargoDetail(block []string) []cargoNote {
	var out []cargoNote
	at, suggesting := "", false
	for _, l := range block {
		t := strings.TrimSpace(l)
		if m := cargoGutter.FindStringSubmatch(l); m != nil {
			// A source or label line that reads as a failure is kept as
			// printed.
			if guard.HasDiagnostic([]byte(t)) {
				if m[1] != "" {
					at = m[1]
				}
				out = append(out, cargoNote{"", t})
				continue
			}
			switch {
			case m[1] != "" && suggesting:
				out = append(out, cargoNote{m[1], strings.TrimSpace(m[2])})
			case m[1] != "":
				at = m[1]
				if strings.TrimSpace(m[2]) != "" {
					out = append(out, cargoNote{at, "|" + strings.TrimRight(m[2], " \t")})
				}
			default:
				// Drop the underline and connector columns before a label.
				if label := strings.TrimSpace(cargoArt.ReplaceAllString(m[2], "")); label != "" {
					out = append(out, cargoNote{at, label})
				}
			}
			continue
		}
		if t == "..." {
			continue
		}
		if strings.HasPrefix(t, "help:") {
			suggesting = true
		} else if strings.HasPrefix(t, "note:") || strings.HasPrefix(t, "= ") {
			suggesting = false
		}
		out = append(out, cargoNote{"", t})
	}
	return out
}

// cargoStatus matches cargo's status lines: the verb right-aligned in twelve
// columns, one space, then the argument shape cargo prints after that verb.
// Text a program prints that only starts with such a word does not match.
var cargoStatus = lazyre.New(`^(?:` +
	`(?:   Compiling|    Checking) [\w-]+ v\d+\.\d+\.\d+\S*(?: \([^)]*\))*` +
	`|    Finished [^\[\]]*\[[^\]]*\] target\(s\) in [\d.]+(?:m [\d.]+)?(?:s| secs)` +
	"|     Running (?:(?:unittests )?\\S+\\.rs \\([^)]*\\)|`[^`]*`|\\S*target[/\\\\]\\S+)" +
	`|   Doc-tests [\w-]+` +
	`| Downloading crates \.\.\.` +
	`|  Downloaded (?:\d+ crates? \([^)]*\) in .*|[\w-]+ v\d+\.\d+\.\d+\S*(?: \([^)]*\))*)` +
	"|    Updating (?:\\S+ index|git repository `[^`]*`|[\\w-]+ v\\d+\\.\\d+\\.\\d+\\S*(?: \\([^)]*\\))* -> \\S+)" +
	`|     Locking \d+ packages? to .*versions?(?: .*)?` +
	`|    Blocking waiting for file lock(?: on .+)?` +
	`|    Building \[[=> ]*\] \d+/\d+.*` +
	`)\s*$`)

// cargoProgress matches the harness lines of a test run that carry no
// diagnosis.
var cargoProgress = lazyre.New(`^\s*(running \d+ tests?$|test .+ \.\.\. ok$|failures:$)`)

// cargoIgnored matches the line that names a test the run did not execute.
var cargoIgnored = lazyre.New(`^test .+ \.\.\. ignored(, .*)?$`)

// cargoStarted splits a progress line into "test x ... ", its verdict and
// whatever another writer put on the same line.
var cargoStarted = lazyre.New(`^(test .+? \.\.\. )(ok|FAILED|ignored(?:, .*)?)?(.*)$`)

// cargoLines splits the output into lines. The harness prints a progress line
// in pieces, so a test's stderr under --nocapture, or cargo's verdict on a
// binary that died, can land on it; that text gets a line of its own.
func cargoLines(raw []byte) []string {
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if m := cargoStarted.FindStringSubmatch(l); m != nil && m[3] != "" {
			lines = append(lines, m[1]+m[2], m[3])
			continue
		}
		lines = append(lines, l)
	}
	return lines
}

// cargoRunning matches the line that opens one test binary's run.
var cargoRunning = lazyre.New(`^running \d+ tests?$`)

// cargoFailed reports a run that did not succeed, including one in which a
// test binary started and never printed its result.
func cargoFailed(lines []string) bool {
	open := 0
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "test result: FAILED"), strings.HasPrefix(l, "error:"), strings.HasPrefix(l, "error["):
			return true
		case strings.HasPrefix(l, "test result:"):
			open--
		case cargoRunning.MatchString(l):
			open++
		}
	}
	return open > 0
}

// reduceCargoTest parses cargo test output. It keeps every "---- name stdout
// ----" block whole (the panic, its location and any captured stderr), every
// build error, every ignored test and every "test result:" line, and drops the
// other per-test progress lines. A failed run also keeps every line this grammar does not know: with
// --nocapture a panic is printed outside any block, and a crash or an abort is
// reported by the runtime and by cargo in free text. Full stays empty: cargo writes no machine-readable reconstruction, so
// the caller keeps the captured bytes for recall.
func reduceCargoTest(raw []byte) Result {
	lines := cargoLines(raw)

	var kept []string
	sawCargo := false
	inBlock := false // inside a "---- name stdout ----" failure block
	inCompileError := false
	var resultLines []string
	failed := cargoFailed(lines)
	blocked := map[string]bool{} // tests with a failure block
	for _, l := range lines {
		if name, ok := strings.CutPrefix(strings.TrimSpace(l), "---- "); ok {
			if name, ok = strings.CutSuffix(name, " stdout ----"); ok {
				blocked[name] = true
			}
		}
	}

	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)

		// The harness may die between printing a test verdict and its
		// newline. Cargo's own error can then start in the middle of a
		// line. The open run is sufficient evidence to keep the crash
		// details even if there is no standalone verdict or result.
		if cargoRunning.MatchString(t) {
			sawCargo = true
		}
		if strings.HasPrefix(t, "test result:") {
			sawCargo = true
			inBlock, inCompileError = false, false
			resultLines = append(resultLines, t)
			continue
		}

		// Build diagnostics: a "error[E…]" or "error:" line, with its
		// following "-->" location and source excerpt until a blank line.
		if strings.HasPrefix(t, "error[") || strings.HasPrefix(t, "error:") || strings.HasPrefix(t, "warning:") {
			sawCargo = true
			inBlock, inCompileError = false, true
			kept = append(kept, line)
			continue
		}
		if inCompileError {
			if t == "" {
				inCompileError = false
				kept = append(kept, "")
			} else {
				kept = append(kept, line)
			}
			continue
		}

		// Start of a failure detail block.
		if strings.HasPrefix(t, "---- ") && strings.HasSuffix(t, " stdout ----") {
			sawCargo = true
			inBlock = true
			kept = append(kept, "", line)
			continue
		}
		if inBlock {
			if strings.HasPrefix(t, "---- ") || strings.HasPrefix(t, "failures:") {
				inBlock = false
				// fall through to handle this line below
			} else {
				kept = append(kept, line)
				continue
			}
		}

		if t == "" {
			if failed && len(kept) > 0 && kept[len(kept)-1] != "" {
				kept = append(kept, "")
			}
			continue
		}
		// The names under "failures:" repeat the block headers. A line the
		// guard counts stays, or the whole view would be discarded: the
		// "FAILED" verdicts, the failures heading and names such as
		// error_path.
		if (cargoStatus.MatchString(line) || cargoProgress.MatchString(line) || blocked[t]) &&
			!guard.HasDiagnostic([]byte(line)) {
			continue
		}
		if failed || errorLog.MatchString(t) || cargoIgnored.MatchString(t) {
			kept = append(kept, line)
		}
	}

	if !sawCargo {
		return Result{}
	}

	var b strings.Builder
	// Result lines first: "test result: FAILED. 1 passed; 1 failed; …".
	for _, r := range resultLines {
		fmt.Fprintf(&b, "%s\n", r)
	}
	body := strings.TrimSpace(strings.Join(kept, "\n"))
	if body != "" {
		b.WriteString("\n")
		b.WriteString(body)
		b.WriteByte('\n')
	}
	text := strings.TrimRight(b.String(), "\n")
	if strings.TrimSpace(text) == "" {
		return Result{}
	}
	cut := strings.Contains(text, "FAILED") || strings.Contains(text, "passed; ")
	return Result{Text: text, Cut: cut}
}
