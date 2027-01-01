package analyze

import (
	"fmt"
	"strings"
)

// planGitDiff recognizes "git diff" and "git show" and collapses the two
// things that dominate their size: lockfile and other generated-file hunks,
// which can contain repeated blocks, and deep diff context, which is trimmed to
// the line next to each change. Every added and removed line is kept whole.
// A format flag the user asked for leaves the command exactly as written.
func planGitDiff(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "git" {
		return Plan{}, false
	}
	switch gitSubcommand(argv) {
	case "diff":
		if gitDiffFormatted(argv) {
			return Plan{}, false
		}
		return Plan{Name: "git-diff", Argv: argv, Reduce: reduceGitDiff}, true
	case "show":
		if gitDiffFormatted(argv) || gitLogFormatted(argv) {
			return Plan{}, false
		}
		return Plan{Name: "git-diff", Argv: argv, Reduce: reduceGitDiff}, true
	}
	return Plan{}, false
}

// gitDiffShape names the flags that change a diff's output away from the
// default unified form.
var gitDiffShape = map[string]bool{
	"--stat": true, "--shortstat": true, "--numstat": true, "--name-only": true,
	"--name-status": true, "--word-diff": true, "--color-words": true,
	"--check": true, "-z": true, "--raw": true, "--summary": true,
	"--dirstat": true, "--compact-summary": true, "--patch-with-stat": true,
	"--output": true, "--relative": true, "--unified": true, "--inter-hunk-context": true,
	"--function-context": true, "-W": true,
}

// gitDiffFormatted reports whether argv reshapes the diff, including a
// context count the user chose ("-U9", "-U0").
func gitDiffFormatted(argv []string) bool {
	for _, a := range argv[1:] {
		name := a
		if i := strings.IndexByte(a, '='); i >= 0 {
			name = a[:i]
		}
		if gitDiffShape[name] {
			return true
		}
		if len(a) >= 2 && a[0] == '-' && a[1] == 'U' {
			return true
		}
	}
	return false
}

// generatedFile names files whose hunks are bulk rather than information:
// lockfiles and generated artifacts. Changes remain visible as exact series
// or verbatim blocks, with the original diff in recall.
var generatedFile = map[string]bool{
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"cargo.lock": true, "go.sum": true, "composer.lock": true,
	"poetry.lock": true, "gemfile.lock": true, "pipfile.lock": true,
	"mix.lock": true, "pubspec.lock": true, "bun.lock": true, "bun.lockb": true,
}

// isGenerated reports whether a path is a lockfile or a generated artifact.
func isGenerated(path string) bool {
	base := path
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	base = strings.ToLower(base)
	if generatedFile[base] {
		return true
	}
	for _, suffix := range []string{".min.js", ".min.css", ".map", ".pb.go", ".pb.cc", ".pb.h"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

// reduceGitDiff parses the default unified diff. File headers, hunk headers
// and every + and - line are kept literally or as exact repeats. A
// non-generated context run longer than two lines may keep only its
// first and last line around a counted marker. The gate refuses anything that is not the default
// shape, so a custom format is never misread.
func reduceGitDiff(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "\ndiff --git ") && !strings.HasPrefix(text, "diff --git ") {
		return Result{}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []string
	cut := false
	i := 0
	// The preamble (git show's commit header and message) is kept as-is.
	for i < len(lines) && !strings.HasPrefix(lines[i], "diff --git ") {
		out = append(out, strings.TrimRight(lines[i], " \t"))
		i++
	}
	for i < len(lines) {
		// A file block starts at "diff --git" and its header runs through
		// the "---"/"+++" pair or, for a binary or mode-only change, to the
		// first hunk header or the next block.
		start := i
		i++ // consume the "diff --git" line itself
		path := ""
		for i < len(lines) && !strings.HasPrefix(lines[i], "diff --git ") &&
			!strings.HasPrefix(lines[i], "@@") {
			if strings.HasPrefix(lines[i], "+++ b/") {
				path = lines[i][len("+++ b/"):]
			} else if strings.HasPrefix(lines[i], "--- a/") && path == "" {
				path = lines[i][len("--- a/"):]
			}
			i++
		}
		header := lines[start:i]
		// The hunk body runs to the next file block.
		bodyStart := i
		for i < len(lines) && !strings.HasPrefix(lines[i], "diff --git ") {
			i++
		}
		body := lines[bodyStart:i]
		if isGenerated(path) {
			// A minified line can itself contain repeated fragments.
			for k, line := range body {
				if s, ok := compactFragments(line); ok {
					body[k] = s
					cut = true
				}
			}
			// Preserve the dependency names, versions, hunk boundaries and
			// even unusual hand edits. Only exact progressions can fold.
			compact, ok := compactSeries(body, 6)
			out = append(out, header...)
			out = append(out, compact...)
			cut = cut || ok
			continue
		}
		out = append(out, header...)
		body = collapseDiffBody(body, &cut)
		compact, ok := compactSeries(body, 1)
		out = append(out, compact...)
		cut = cut || ok
	}
	if len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: cut}
}

// collapseDiffBody keeps hunk headers, every added and removed line and the
// "\ No newline" marker. A context run longer than two lines keeps its first
// and last line, with the number of lines between them stated in their place,
// so positions can still be counted from the hunk header. Body lines start
// with a space, "+", "-" or "\", so the marker cannot pass for one. The run
// stays whole when the marker would not be shorter.
func collapseDiffBody(body []string, cut *bool) []string {
	var out []string
	i := 0
	for i < len(body) {
		l := body[i]
		if strings.HasPrefix(l, " ") {
			j := i
			for j < len(body) && strings.HasPrefix(body[j], " ") {
				j++
			}
			run := body[i:j]
			if len(run) > 2 {
				marker := fmt.Sprintf("… %d unchanged lines omitted", len(run)-2)
				if len(marker) < len(strings.Join(run[1:len(run)-1], "\n")) {
					run = []string{run[0], marker, run[len(run)-1]}
					*cut = true
				}
			}
			out = append(out, run...)
			i = j
			continue
		}
		out = append(out, l)
		i++
	}
	return out
}

// compactFragments accepts only a complete series of semicolon-terminated
// fragments. Splitting here is textual and makes no assumptions about JS.
func compactFragments(line string) (string, bool) {
	if len(line) < 512 || len(line) > 1<<20 || (line[0] != '+' && line[0] != '-') || !strings.HasSuffix(line, ";") {
		return "", false
	}
	n := strings.Count(line, ";")
	if n < 4 || n > 100000 {
		return "", false
	}
	chunks := strings.SplitAfter(line[1:], ";")
	view, ok := compactSeries(chunks[:n], 1)
	if !ok || len(view) != 1 {
		return "", false
	}
	return line[:1] + strings.Replace(view[0], " × 1 lines", " fragments joined", 1), true
}
