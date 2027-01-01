package analyze

import (
	"strings"
	"tokensaver/internal/lazyre"
)

// planPrettier recognizes prettier and regroups its "--check" result. Prettier
// prints one "[warn] path" line per unformatted file; the analyzer lists each
// directory once with its files, the same regrouping the search analyzers do,
// and keeps the summary line. Nothing is dropped.
func planPrettier(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "prettier" {
		return Plan{}, false
	}
	// Only --check produces the per-file list this analyzer regroups; a plain
	// run formats to stdout and --write edits in place. --list-different is
	// the same list without the "[warn]" prefix and is handled too.
	if !hasFlag(argv, "--check", "-c", "--list-different", "-l") {
		return Plan{}, false
	}
	return Plan{Name: "prettier", Argv: argv, Reduce: reducePrettier}, true
}

// planFileLister recognizes black and isort, whose "--check" / "--check-only"
// forms print one line per file that would change. Their per-file list is
// regrouped by directory the same way prettier's is; a run that reformats in
// place or prints the formatted file is left alone.
func planFileLister(argv []string) (Plan, bool) {
	switch baseName(argv[0]) {
	case "black":
		// --check is required: without it black rewrites the files.
		if !hasFlag(argv, "--check", "--check=1", "--diff", "--check=0") {
			return Plan{}, false
		}
		if hasFlag(argv, "--diff") {
			return Plan{}, false
		}
		return Plan{Name: "black", Argv: argv, Reduce: reducePrettier}, true
	case "isort":
		// --check-only is required: without it isort rewrites the files.
		if !hasFlag(argv, "--check-only", "--check", "-c") {
			return Plan{}, false
		}
		return Plan{Name: "isort", Argv: argv, Reduce: reducePrettier}, true
	}
	return Plan{}, false
}

// prettierWarn matches "[warn] path" from prettier --check.
var prettierWarn = lazyre.New(`(?m)^\[warn\] (.+)$`)

// prettierSummary matches the "Code style issues found in N files" trailer.
var prettierSummary = lazyre.New(`^\[warn\] Code style issues`)

// blackReformat matches black's "would reformat <path>".
var blackReformat = lazyre.New(`(?m)^would reformat (.+)$`)

// isortError matches isort's per-file result, "ERROR: <path> Imports are
// incorrectly sorted and/or formatted." (isort/api.py). The path is anchored
// between the "ERROR: " prefix and that exact sentence, so a path containing a
// space survives whole; isort's other "ERROR: …" lines are run-level and are
// kept verbatim rather than mistaken for a file.
var isortError = lazyre.New(`(?m)^ERROR: (.+) Imports are incorrectly sorted and/or formatted\.$`)

// prettierPlainLine matches a bare path from prettier --list-different.
var prettierPlainLine = lazyre.New(`^.+\.(ts|tsx|js|jsx|json|md|css|scss|html|yml|yaml|vue|svelte)$`)

// reducePrettier regroups a "one line per file" change list — prettier's
// --check / --list-different, black's --check and isort's --check-only — by
// directory. Every file keeps its place; the repeated directory prefix and the
// per-line marker are written once. The tool's own summary lines are kept.
func reducePrettier(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")

	var paths []string
	var kept []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if m := prettierWarn.FindStringSubmatch(line); m != nil {
			if prettierSummary.MatchString(line) {
				kept = append(kept, t)
				continue
			}
			paths = append(paths, trimPath(m[1]))
			continue
		}
		if m := blackReformat.FindStringSubmatch(line); m != nil {
			paths = append(paths, trimPath(m[1]))
			continue
		}
		if m := isortError.FindStringSubmatch(line); m != nil {
			paths = append(paths, trimPath(m[1]))
			continue
		}
		// Any other isort "ERROR: …" line is run-level (a missing root or an
		// unrecoverable parse), not a file to regroup. Keep it verbatim.
		if strings.HasPrefix(t, "ERROR:") {
			kept = append(kept, t)
			continue
		}
		if t == "" {
			continue
		}
		if strings.HasPrefix(t, "Checking formatting") {
			kept = append(kept, t)
			continue
		}
		// A bare path list from prettier --list-different.
		if prettierPlainLine.MatchString(t) {
			paths = append(paths, t)
			continue
		}
		// black's footer ("Oh no! …", "N files would be reformatted.") and
		// any other status line are kept.
		kept = append(kept, strings.TrimRight(line, " \t"))
	}
	if len(paths) == 0 {
		return Result{}
	}
	// The regrouped line separates names with a space, so a name that itself
	// contains a space or a tab cannot be written back unambiguously: a reader
	// could not tell one file "has space.py" from two files "has" and
	// "space.py". Refuse rather than emit a wrong file list, the same rule the
	// find analyzer follows.
	for _, p := range paths {
		if strings.ContainsAny(p, " \t") {
			return Result{}
		}
	}
	// Group by directory, preserving first-appearance order.
	var order []string
	by := map[string][]string{}
	for _, p := range paths {
		dir, name := splitPath(p)
		if _, ok := by[dir]; !ok {
			order = append(order, dir)
		}
		by[dir] = append(by[dir], name)
	}
	out := make([]string, 0, len(order)+len(kept))
	out = append(out, kept...)
	for _, dir := range order {
		out = append(out, dir+"/ "+strings.Join(by[dir], " "))
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// t2 trims a captured path.
func trimPath(s string) string { return strings.TrimSpace(s) }
