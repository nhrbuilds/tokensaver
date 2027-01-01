package rewrite

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"tokensaver/internal/filters"
)

// changesPath reports that some part of the line clears or changes PATH, so a
// spliced command might no longer resolve. An absolute prefix would survive
// that, but "env -i" also drops HOME and the rest of the environment tokensaver
// runs with, and permission rules written for the bare name would stop
// matching. The whole line runs as written instead.
func changesPath(src string, file *syntax.File) bool {
	found := false
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Assign:
			if n.Name != nil && n.Name.Value == "PATH" && !n.Naked {
				found = true
			}
			// export "PATH=/x" parses as a bare word.
			if n.Name == nil && n.Value != nil && strings.HasPrefix(unquoted(src, n.Value), "PATH=") {
				found = true
			}
		case *syntax.CallExpr:
			words := make([]string, len(n.Args))
			for i, w := range n.Args {
				words[i] = unquoted(src, w)
			}
			for i, w := range words {
				rest := words[i+1:]
				switch filepath.Base(w) {
				case "unset":
					found = found || slices.Contains(rest, "PATH")
				case "exec":
					found = found || len(rest) > 0 && strings.HasPrefix(rest[0], "-") && strings.Contains(rest[0], "c")
				case "env":
					found = found || envChangesPath(rest)
				}
			}
		}
		return !found
	})
	return found
}

// envChangesPath reads env's options and assignments up to the command.
func envChangesPath(args []string) bool {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-" || a == "--ignore-environment" || strings.HasPrefix(a, "PATH="):
			return true
		case a == "-u" || a == "--unset":
			i++
			if i < len(args) && args[i] == "PATH" {
				return true
			}
		case a == "--unset=PATH" || a == "-uPATH" || strings.HasPrefix(a, "--split-string"):
			return true
		case a == "-C" || a == "--chdir":
			i++
		case strings.HasPrefix(a, "--") || strings.HasPrefix(a, "-u"):
		case strings.HasPrefix(a, "-"):
			// -i clears the environment; -S hides further options.
			if strings.ContainsAny(a, "iS") {
				return true
			}
		case !strings.Contains(a, "="):
			return false
		}
	}
	return false
}

func unquoted(src string, w *syntax.Word) string {
	if lit, ok := literal(w); ok {
		return lit
	}
	return strings.NewReplacer(`"`, "", `'`, "").Replace(src[w.Pos().Offset():w.End().Offset()])
}

// plain returns a word's value when the shell passes it on exactly: no
// expansion, glob, brace, tilde or escape.
func plain(w *syntax.Word) (string, bool) {
	for i, p := range w.Parts {
		switch part := p.(type) {
		case *syntax.Lit:
			if strings.ContainsAny(part.Value, "*?[{\\") || i == 0 && strings.HasPrefix(part.Value, "~") {
				return "", false
			}
		case *syntax.SglQuoted:
			if part.Dollar {
				return "", false
			}
		case *syntax.DblQuoted:
			if part.Dollar {
				return "", false
			}
		}
	}
	return literal(w)
}

// readOnly reports that every statement on the line is a plain command from a
// small read-only set that reads inside the workspace. Agents whose reply must say "allow" get a rewrite only
// then, because the decision covers the whole line.
func readOnly(stmts []*syntax.Stmt, in scope) bool {
	for _, s := range stmts {
		if s.Background || s.Coprocess || s.Negated || len(s.Redirs) > 0 {
			return false
		}
		switch c := s.Cmd.(type) {
		case *syntax.BinaryCmd:
			if (c.Op != syntax.AndStmt && c.Op != syntax.OrStmt) || !readOnly([]*syntax.Stmt{c.X, c.Y}, in) {
				return false
			}
		case *syntax.CallExpr:
			if len(c.Assigns) > 0 || len(c.Args) == 0 {
				return false
			}
			argv := make([]string, len(c.Args))
			for i, w := range c.Args {
				value, ok := plain(w)
				if !ok {
					return false
				}
				argv[i] = value
			}
			if !readOnlyArgv(argv) || !in.approved(argv) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// readOnlyArgv matches the command name exactly: a path such as ./ls could be
// any program.
func readOnlyArgv(argv []string) bool {
	args := argv[1:]
	switch argv[0] {
	case "cat", "head", "tail", "wc", "ls", "pwd", "du", "df", "grep":
		return true
	case "find":
		return !slices.ContainsFunc(args, func(a string) bool {
			switch a {
			case "-delete", "-exec", "-execdir", "-ok", "-okdir", "-fls", "-fprint", "-fprint0", "-fprintf":
				return true
			}
			return false
		})
	case "tree":
		// -o writes a file and -R can write 00Tree.html files.
		return !slices.ContainsFunc(args, func(a string) bool {
			return strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.ContainsAny(a, "oR")
		})
	case "git":
		// No global options: -c and friends can name programs to run.
		if len(args) == 0 || !slices.Contains([]string{"status", "log", "diff", "show"}, args[0]) {
			return false
		}
		return !slices.ContainsFunc(args[1:], func(a string) bool {
			name, _, _ := strings.Cut(a, "=")
			if !strings.HasPrefix(name, "--") || name == "--" {
				return false
			}
			// git accepts unambiguous abbreviations of long options.
			return slices.ContainsFunc([]string{"--output", "--ext-diff", "--textconv", "--exec"}, func(bad string) bool {
				return strings.HasPrefix(bad, name) || strings.HasPrefix(name, bad)
			})
		})
	}
	return false
}

// fileReaders print file contents or names. The value is true for those that
// read the working directory when no path is given.
var fileReaders = map[string]bool{
	"cat": false, "head": false, "tail": false, "less": false, "more": false, "nl": false, "tac": false,
	"bat": false, "sort": false, "uniq": false, "cut": false, "wc": false, "diff": false, "cmp": false,
	"stat": false, "file": false, "strings": false, "xxd": false, "od": false, "hexdump": false,
	"sed": false, "awk": false, "jq": false, "yq": false, "grep": false, "egrep": false, "fgrep": false,
	"rg": true, "ag": true, "fd": true, "ls": true, "find": true, "tree": true, "du": true,
}

// gitContent are git subcommands that print file contents without naming them.
var gitContent = []string{"diff", "show", "log", "grep", "blame", "annotate", "cat-file", "stash", "whatchanged"}

// plainGrepFlags take no value and do not widen what grep reads.
var plainGrepFlags = regexp.MustCompile(`^-[ivnHhcloqsxwFEGPabz0-9]+$`)

// mayReadDenied reports that the line could read a path the user denied. It
// fails closed: an unreadable word, a directory or a missing file counts.
func mayReadDenied(file *syntax.File, denied func(string) bool) bool {
	unsure, changedDir, readsFiles := false, false, false
	syntax.Walk(file, func(node syntax.Node) bool {
		switch n := node.(type) {
		case *syntax.Redirect:
			if n.Op == syntax.RdrIn || n.Op == syntax.RdrInOut {
				path, ok := plain(n.Word)
				unsure = unsure || !ok || denied(path)
			}
		case *syntax.CallExpr:
			words := make([]string, len(n.Args))
			exact := make([]bool, len(n.Args))
			for i, w := range n.Args {
				words[i], exact[i] = plain(w)
			}
			argv, at := filters.Effective(words)
			if len(argv) == 0 {
				break
			}
			if slices.Contains(exact[at:], false) {
				unsure = true
				break
			}
			name, args := filepath.Base(argv[0]), argv[1:]
			changedDir = changedDir || name == "cd" || name == "pushd"
			for _, a := range args {
				_, value, ok := strings.Cut(a, "=")
				unsure = unsure || denied(a) || ok && denied(value)
			}
			if name == "git" {
				if slices.ContainsFunc(args, func(a string) bool { return slices.Contains(gitContent, a) }) {
					unsure = true
				}
			} else if readsCwd, ok := fileReaders[name]; ok {
				readsFiles = true
				unsure = unsure || !operandsKnown(name, readsCwd, args)
			}
		}
		return !unsure
	})
	// Operands after cd resolve somewhere this check did not look.
	return unsure || changedDir && readsFiles
}

// operandsKnown reports that every path a file command names is an existing
// regular file, so it reads nothing beyond the names already checked.
func operandsKnown(name string, readsCwd bool, args []string) bool {
	grep := name == "grep" || name == "egrep" || name == "fgrep"
	// The first operand of a search tool is its pattern.
	pattern := grep || name == "rg" || name == "ag" || name == "fd"
	paths, flags := 0, true
	for _, a := range args {
		if flags && a == "--" {
			flags = false
			continue
		}
		if flags && len(a) > 1 && a[0] == '-' {
			// A flag may carry a file or turn on recursion.
			if grep && !plainGrepFlags.MatchString(a) || strings.ContainsAny(a, "=./") {
				return false
			}
			continue
		}
		if pattern {
			pattern = false
			continue
		}
		info, err := os.Stat(a)
		if err != nil {
			// A number is a flag's value, as in head -n 5.
			if _, numErr := strconv.Atoi(a); numErr == nil && os.IsNotExist(err) {
				continue
			}
			return false
		}
		if !info.Mode().IsRegular() {
			return false
		}
		paths++
	}
	return paths > 0 || !readsCwd
}
