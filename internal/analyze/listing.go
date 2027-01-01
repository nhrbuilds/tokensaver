package analyze

import (
	"fmt"
	"strings"
	"tokensaver/internal/guard"
)

// planListing recognizes ls and tree. A long form runs as written, because
// its permission, owner and date columns are what was asked for. Recursive listings and tree collapse well-known bulk directories to an
// entry count. Every name a reader could have seen is still present.
func planListing(argv []string) (Plan, bool) {
	switch baseName(argv[0]) {
	case "ls":
		if hasFlag(argv, "-i", "--inode", "-s", "--size", "-k", "--kibibytes", "-m", "--format=commas", "-x") {
			return Plan{}, false
		}
		if shortFlag(argv, 'l') || shortFlag(argv, 'g') || shortFlag(argv, 'o') || shortFlag(argv, 'n') ||
			hasFlag(argv, "--format=long", "--format=verbose", "--full-time") {
			return Plan{}, false
		}
		if shortFlag(argv, 'R') {
			return Plan{Name: "ls-recursive", Argv: argv, Reduce: reduceLsRecursive}, true
		}
		return Plan{}, false
	case "tree":
		if hasFlag(argv, "-J", "--json", "-x", "--xml", "-H", "--hintro", "--du", "--inodes", "--device") {
			return Plan{}, false
		}
		return Plan{Name: "tree", Argv: argv, Reduce: reduceTree}, true
	}
	return Plan{}, false
}

// shortFlag reports whether a single-letter flag appears alone or inside a
// short-flag cluster such as "-la".
func shortFlag(argv []string, letter byte) bool {
	for _, a := range argv[1:] {
		if len(a) >= 2 && a[0] == '-' && a[1] != '-' {
			for i := 1; i < len(a); i++ {
				if a[i] == letter {
					return true
				}
			}
		}
	}
	return false
}

// bulkDir names directories whose full listing is bulk rather than
// information. Their contents collapse to an entry count.
var bulkDir = map[string]bool{
	"node_modules": true, ".git": true, "target": true, "dist": true,
	"build": true, "__pycache__": true, "vendor": true, ".next": true,
	"out": true, "coverage": true, ".cache": true,
}

// reduceLsRecursive collapses bulk-directory sections of "ls -R": the section
// header stays with an entry count, and the entries and subsections below it
// are counted. Other sections are kept whole.
func reduceLsRecursive(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, ":") {
		return Result{}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	// Every section starts with a "path:" header; anything before the first
	// one is not an ls -R listing.
	if !strings.HasSuffix(strings.TrimRight(lines[0], " \t"), ":") {
		return Result{}
	}
	var out []string
	cut := false
	skipPrefix := ""
	count := 0
	first := true // the listed root: it is never collapsed, it is the point
	flush := func() {
		if count > 0 {
			out = append(out, fmt.Sprintf("  (%d entries collapsed)", count))
			count = 0
		}
	}
	for _, l := range lines {
		t := strings.TrimRight(l, " \t")
		isHeader := strings.HasSuffix(t, ":") && !strings.HasPrefix(t, " ")
		if isHeader {
			path := strings.TrimSuffix(t, ":")
			if skipPrefix != "" && (path == skipPrefix || strings.HasPrefix(path, skipPrefix+"/")) {
				count++
				continue
			}
			skipPrefix = ""
			flush()
			if bulkDir[pathBase(path)] && !first {
				skipPrefix = path
				out = append(out, t)
				cut = true
				continue
			}
			first = false
			out = append(out, t)
			continue
		}
		if skipPrefix != "" {
			if t != "" {
				count++
			}
			continue
		}
		out = append(out, t)
	}
	flush()
	if !cut {
		return Result{}
	}
	view := strings.Join(out, "\n")
	if guard.Hides(raw, []byte(view)) {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}

func pathBase(p string) string {
	p = strings.TrimSuffix(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// treeBranch locates the "├── " or "└── " marker of a tree line. Its byte
// index is the depth column; deeper entries sit further right.
func treeBranch(l string) (col int, ok bool) {
	for _, glyph := range []string{"├── ", "└── "} {
		if i := strings.Index(l, glyph); i >= 0 {
			return i + len(glyph), true
		}
	}
	return 0, false
}

// reduceTree collapses the subtree under each bulk directory to an entry
// count, keeping the directory line itself with its branch. Everything else,
// including the "N directories, M files" summary, is kept whole.
func reduceTree(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.Contains(text, "├── ") && !strings.Contains(text, "└── ") {
		return Result{}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []string
	cut := false
	collapseCol := -1
	count := 0
	flush := func() {
		if count > 0 {
			out = append(out, fmt.Sprintf("    (%d entries collapsed)", count))
			count = 0
		}
	}
	for _, l := range lines {
		col, ok := treeBranch(l)
		if collapseCol >= 0 {
			if !ok || col > collapseCol {
				count++
				continue
			}
			flush()
			collapseCol = -1
		}
		if ok {
			name := l[col:]
			if bulkDir[strings.TrimSuffix(name, "/")] {
				flush()
				out = append(out, l+"/")
				collapseCol = col
				cut = true
				continue
			}
		}
		out = append(out, l)
	}
	flush()
	if !cut {
		return Result{}
	}
	view := strings.Join(out, "\n")
	if guard.Hides(raw, []byte(view)) {
		return Result{}
	}
	return Result{Text: view, Cut: true}
}
