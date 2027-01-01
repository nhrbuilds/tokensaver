package analyze

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"tokensaver/internal/lazyre"
)

// planGrep recognizes grep and ripgrep and regroups their recursive output by
// file. Grouping is a regrouping, not a sample: every match keeps its line
// number and content, and only the repeated path prefix is written once per
// file. Nothing a reader could have seen is dropped.
func planGrep(argv []string) (Plan, bool) {
	if !isSearcher(baseName(argv[0])) {
		return Plan{}, false
	}
	// A detail flag changes the output into counts, filenames or a
	// machine-readable form the grouping would destroy; the command is left
	// exactly as written and the generic path handles it.
	if hasGrepDetail(argv) {
		return Plan{}, false
	}
	in := func(dir string) Reducer {
		return func(raw []byte) Result {
			proven := provenFile(dir, argv)
			if len(raw) > 512 && numberedGrep(argv) {
				return compactSearch(raw, proven)
			}
			return reduceGrepWith(raw, proven)
		}
	}
	return Plan{Name: "grep", Argv: argv, Reduce: in(""), InDir: in}, true
}

// isSearcher reports whether the command word is a grep-like recursive
// searcher whose output is "path:line:content".
func isSearcher(name string) bool {
	switch name {
	case "grep", "egrep", "fgrep", "rg", "ripgrep":
		return true
	}
	return false
}

// grepDetail names the flags that change the output shape: counts, only the
// filenames, only the match, quiet, JSON, null-separated fields and context.
// Any of them disables the grouping so the requested form is preserved.
var grepDetail = map[string]bool{
	"-c": true, "--count": true, "-l": true, "--files-with-matches": true,
	"-L": true, "--files-without-match": true, "-o": true, "--only-matching": true,
	"-q": true, "--quiet": true, "--silent": true, "-h": true, "--no-filename": true,
	"--json": true, "-Z": true, "--null": true, "-z": true, "--null-data": true,
	"-A": true, "-B": true, "-C": true, "--after-context": true, "--before-context": true,
	"--context": true, "--passthru": true, "--passthrough": true, "--no-line-number": true,
	"-N": true, "--files": true, "--type-list": true, "-e": true, "--regexp": true,
	"-f": true, "--file": true, "--FIELD": true,
	"--heading": true, "--vimgrep": true, "--column": true,
	"--field-match-separator": true, "--byte-offset": true, "-b": true,
}

// hasGrepDetail reports whether argv carries a shape-changing flag, including
// clustered short flags such as "-cn".
func hasGrepDetail(argv []string) bool {
	for _, a := range argv[1:] {
		name := a
		if i := strings.IndexByte(a, '='); i >= 0 {
			name = a[:i]
		}
		if grepDetail[name] {
			return true
		}
		// A cluster of single-letter flags: any letter that is a detail flag
		// disqualifies the grouping.
		if len(a) > 2 && a[0] == '-' && a[1] != '-' {
			for _, c := range a[1:] {
				if grepDetail["-"+string(c)] {
					return true
				}
			}
		}
		// A context flag with a count, "-C3".
		if len(a) >= 3 && a[0] == '-' && a[1] != '-' && (a[1] == 'A' || a[1] == 'B' || a[1] == 'C') {
			return true
		}
	}
	return false
}

// provenFile reports whether a prefix is provably a filename the searcher
// printed. Output of a single-file search carries no filename, so a log
// timestamp or any other colon in the text would otherwise be read as one. The
// prefix must be an existing regular file that this invocation prints: under a
// directory operand, any file when no operand names one (the working directory
// is searched), or one of several file operands (any one with -H).
// Relative names are resolved against cwdDir, where the command ran.
func provenFile(cwdDir string, argv []string) func(string) bool {
	stat := func(p string) (os.FileInfo, error) {
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwdDir, p)
		}
		return os.Stat(p)
	}
	var files, dirs []string
	for _, a := range argv[1:] {
		if strings.HasPrefix(a, "-") {
			continue
		}
		if fi, err := stat(a); err != nil {
			continue
		} else if fi.IsDir() {
			dirs = append(dirs, filepath.Clean(a))
		} else {
			files = append(files, filepath.Clean(a))
		}
	}
	named := shortFlag(argv, 'H') || hasFlag(argv, "--with-filename")
	cwd := len(files) == 0 && len(dirs) == 0
	return func(p string) bool {
		if fi, err := stat(p); err != nil || !fi.Mode().IsRegular() {
			return false
		}
		p = filepath.Clean(p)
		if cwd || ((named || len(files) > 1) && slices.Contains(files, p)) {
			return true
		}
		for _, d := range dirs {
			if rel, err := filepath.Rel(d, p); err == nil && filepath.IsLocal(rel) {
				return true
			}
		}
		return false
	}
}

// grepPathLine matches "path:12:content", the recursive grep form with line
// numbers.
var grepPathLine = lazyre.New(`^([^:]+):(\d+):(.*)$`)

// grepPathOnly matches "path:content", the recursive grep form without line
// numbers (ripgrep defaults to this when its output is a pipe).
var grepPathOnly = lazyre.New(`^([^:]+):(.*)$`)

// grepAmbiguousTail matches text that still begins with a "path:digits:"
// boundary after a first split. grep separates its fields with a colon and does
// not escape a colon inside a file name, so "src/sub:12/f.go:1:x" is genuinely
// ambiguous: the first ":"-split reads it as file "src/sub" with line 12 and
// content "/f.go:1:x", which is a wrong file and a wrong line number that the
// reader cannot tell from a correct one. When the text left after a split
// still looks like "path:digits:", the split cannot be trusted and the
// analyzer refuses, the same rule find and the per-file listers follow.
var grepAmbiguousTail = lazyre.New(`^\S*[./\\]\S*:\d+:`)

// grepRecord is one parsed match.
type grepRecord struct {
	file    string
	num     string
	hasNum  bool
	content string
}

// reduceGrep groups a grep-like result by file. Every line must be a match in
// one of the two recursive shapes and a path must look like a path (a
// directory separator or a file extension), so a single-file result whose
// lines are "12:content" is left to the generic path rather than mistaken for
// a path. A line whose field boundary is ambiguous — a colon inside the file
// name, which would be read as a line number — makes the analyzer refuse, so a
// wrong path is never printed. When the shape is not uniform the analyzer
// refuses, and nothing is lost.
func reduceGrep(raw []byte) Result {
	return reduceGrepWith(raw, func(string) bool { return true })
}

// reduceGrepWith is reduceGrep limited to prefixes that isFile accepts.
func reduceGrepWith(raw []byte, isFile func(string) bool) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 {
		return Result{}
	}

	numbered := true
	for _, l := range lines {
		if !grepPathLine.MatchString(l) {
			numbered = false
			break
		}
	}
	var recs []grepRecord
	if numbered {
		for _, l := range lines {
			m := grepPathLine.FindStringSubmatch(l)
			if !looksLikePath(m[1]) || grepAmbiguousTail.MatchString(m[3]) {
				return Result{}
			}
			recs = append(recs, grepRecord{file: m[1], num: m[2], hasNum: true, content: m[3]})
		}
	} else {
		// The no-line-number form is only trusted when every path carries a
		// separator, so "12:content" from a single file cannot pass as a path.
		for _, l := range lines {
			m := grepPathOnly.FindStringSubmatch(l)
			if m == nil || !strings.Contains(m[1], "/") || grepAmbiguousTail.MatchString(m[2]) {
				return Result{}
			}
			recs = append(recs, grepRecord{file: m[1], content: m[2]})
		}
	}
	if len(recs) == 0 {
		return Result{}
	}
	// Grouping two files' worth of matches is the smallest useful case; a
	// single file only loses the repeated prefix once and is not worth a
	// recall entry, but the never-worse guard decides that anyway.
	var out []string
	cur := ""
	proven := map[string]bool{}
	for _, r := range recs {
		ok, seen := proven[r.file]
		if !seen {
			ok = isFile(r.file)
			proven[r.file] = ok
		}
		if !ok {
			return Result{}
		}
		if r.file != cur {
			out = append(out, r.file)
			cur = r.file
		}
		if r.hasNum {
			out = append(out, "  "+r.num+":"+r.content)
		} else {
			out = append(out, "  "+r.content)
		}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}

// looksLikePath reports whether a candidate is a path rather than a bare line
// number: it carries a directory separator or a file extension, and is not all
// digits. It is deliberately strict, so a misread line makes the analyzer
// refuse instead of regrouping noise.
func looksLikePath(p string) bool {
	if p == "" || allDigits(p) {
		return false
	}
	if strings.Contains(p, "/") {
		return true
	}
	// A directory-less file such as "main.go": a dot that is not the first or
	// last rune.
	if i := strings.LastIndexByte(p, '.'); i > 0 && i < len(p)-1 {
		return true
	}
	return false
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(s) > 0
}

// planFind recognizes find and fd and groups their plain path listings by
// directory, the way "find . -name '*.go'" reads far more compactly as one
// line per directory. Only a bare listing is grouped: any action that changes
// the output (-print0, -printf, -ls, -exec) leaves the command alone, and an
// error line from find disables the grouping so nothing is mistaken for a
// path.
func planFind(argv []string) (Plan, bool) {
	switch baseName(argv[0]) {
	case "find":
		if hasFindAction(argv) {
			return Plan{}, false
		}
		return Plan{Name: "find", Argv: argv, Reduce: reduceFind}, true
	case "fd":
		if hasFlag(argv, "-x", "--exec", "--exec-batch", "-0", "--print0", "-l", "--list-details", "--format") {
			return Plan{}, false
		}
		return Plan{Name: "fd", Argv: argv, Reduce: reduceFind}, true
	}
	return Plan{}, false
}

// findAction names the find options that change its output away from a plain
// path listing.
var findAction = map[string]bool{
	"-print0": true, "-printf": true, "-fprintf": true, "-ls": true, "-fls": true,
	"-exec": true, "-execdir": true, "-ok": true, "-okdir": true, "-delete": true,
	"-fprint": true, "-fprint0": true, "-quit": true,
}

func hasFindAction(argv []string) bool {
	for _, a := range argv[1:] {
		if findAction[a] {
			return true
		}
	}
	return false
}

// splitPath splits a path into its directory (with a trailing separator
// removed) and its final name.
func splitPath(p string) (dir, name string) {
	i := strings.LastIndexByte(p, '/')
	if i < 0 {
		return ".", p
	}
	if i == 0 {
		return "/", p[1:]
	}
	return p[:i], p[i+1:]
}
