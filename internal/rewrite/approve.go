package rewrite

// The checks behind an "allow" reply: a read-only command still has to read
// inside the workspace, skip secret files and run no program that
// configuration names. Everything here fails closed.

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// scope is where an approved line runs: dir resolves its relative paths and
// nothing outside root may be read.
type scope struct{ dir, root string }

// newScope resolves the directories. It fails for a workspace as wide as the
// home directory or the file system root.
func newScope(dir, root string) (scope, bool) {
	wd, err := os.Getwd()
	if err != nil {
		return scope{}, false
	}
	if root == "" {
		root = wd
	}
	if dir == "" {
		dir = root
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || root == filepath.Dir(root) {
		return scope{}, false
	}
	if home, err := os.UserHomeDir(); err == nil {
		if h, err := filepath.EvalSymlinks(home); err == nil && h == root {
			return scope{}, false
		}
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil || !within(root, dir) {
		return scope{}, false
	}
	return scope{dir: dir, root: root}, true
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// secretPath matches files that usually hold credentials.
var secretPath = regexp.MustCompile(`(?i)(^|/)(` +
	`\.env(\.[^/]*)?|[^/]*\.env|\.envrc|\.netrc|\.npmrc|\.pypirc|\.pgpass|\.htpasswd|\.git-credentials` +
	`|\.ssh|\.aws|\.gnupg|\.kube|\.docker|id_(rsa|dsa|ecdsa|ed25519)[^/]*` +
	`|[^/]*\.(pem|key|p12|pfx|keystore|jks|tfvars|tfstate)(\.backup)?` +
	`|credentials(\.[^/]*)?|secrets?(\.[^/]*)?)(/|$)`)

func secret(path string) bool { return secretPath.MatchString(filepath.ToSlash(path)) }

// readable reports that path resolves inside the workspace, links included,
// and names no secret file. A path that does not exist yet resolves through
// its nearest existing parent.
func (s scope) readable(path string) bool {
	if path == "" || (!filepath.IsAbs(path) && (os.IsPathSeparator(path[0]) || filepath.VolumeName(path) != "")) {
		return false
	}
	if !filepath.IsAbs(path) {
		// Not Join: it would remove "link/.." before the link is followed.
		path = s.dir + string(filepath.Separator) + path
	}
	if slices.Contains(strings.Split(filepath.ToSlash(path), "/"), "..") {
		return false
	}
	missing := ""
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			path = filepath.Join(resolved, missing)
			break
		}
		if _, lerr := os.Lstat(path); lerr == nil || path == filepath.Dir(path) {
			return false // a dangling link, or nothing to resolve
		}
		missing = filepath.Join(filepath.Base(path), missing)
		path = filepath.Dir(path)
	}
	rel, err := filepath.Rel(s.root, path)
	return err == nil && within(s.root, path) && !secret(rel)
}

// maxTree bounds the walk that checks a recursive search.
const maxTree = 20000

// readableTree reports that a recursive read of path meets no secret file and
// no link that leaves the workspace.
func (s scope) readableTree(path string) bool {
	if !s.readable(path) {
		return false
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(s.dir, path)
	}
	seen := 0
	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if seen++; seen > maxTree {
			return fs.ErrInvalid
		}
		if rel, err := filepath.Rel(s.root, p); err != nil || secret(rel) {
			return fs.ErrPermission
		}
		if d.Type()&fs.ModeSymlink != 0 && !s.readable(p) {
			return fs.ErrPermission
		}
		// A remote URL can carry a password or token.
		if d.Name() == "config" && filepath.Base(filepath.Dir(p)) == ".git" {
			if data, err := os.ReadFile(p); err != nil || urlCredential.Match(data) {
				return fs.ErrPermission
			}
		}
		return nil
	})
	return err == nil
}

var urlCredential = regexp.MustCompile(`://[^/\s]+@`)

// approved reports that one command of a read-only kind reads only what the
// workspace scope allows and runs nothing that configuration names.
func (s scope) approved(argv []string) bool {
	name, args := argv[0], argv[1:]
	switch name {
	case "pwd":
		return true
	case "git":
		return s.gitApproved(args[0], args[1:])
	case "find":
		return s.findApproved(args)
	}
	return s.readerApproved(name, args)
}

// The flags that widen what a reader reads: following links, or taking paths
// or patterns from a file.
var wideFlags = map[string]*regexp.Regexp{
	"wc":   regexp.MustCompile(`^--files0`),
	"du":   regexp.MustCompile(`^(--files0|--exclude-from|--dereference|-[a-zA-Z]*[LXD])`),
	"ls":   regexp.MustCompile(`^(--dereference$|-[a-zA-Z]*L)`),
	"tree": regexp.MustCompile(`file|^-[a-zA-Z]*l`),
}

// grepFlag matches the grep flags that neither read a file nor follow links.
var grepFlag = regexp.MustCompile(`^(-[rivnHhcloqsxwFEGPabIz]+|-[ABCm]\d*|-e` +
	`|--(recursive|ignore-case|line-number|count|files-with(out)?-match(es)?|word-regexp|fixed-strings|extended-regexp|only-matching|color(=\w+)?|(include|exclude|exclude-dir)=[^/]*))$`)

func (s scope) readerApproved(name string, args []string) bool {
	grep := name == "grep"
	var operands []string
	recursive, patternGiven, flags := false, false, true
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case flags && a == "--":
			flags = false
		case flags && len(a) > 1 && a[0] == '-':
			if grep {
				if !grepFlag.MatchString(a) {
					return false
				}
				short := !strings.HasPrefix(a, "--")
				recursive = recursive || a == "--recursive" || short && strings.Contains(a, "r")
				if a == "-e" {
					patternGiven = true
					i++
				}
				continue
			}
			if re := wideFlags[name]; re != nil && re.MatchString(a) {
				return false
			}
			// A joined value must not smuggle in a path.
			if _, value, ok := strings.Cut(a, "="); ok && strings.Contains(value, "/") {
				return false
			}
		default:
			operands = append(operands, a)
		}
	}
	if grep && !patternGiven {
		if len(operands) == 0 {
			return false
		}
		operands = operands[1:]
	}
	if len(operands) == 0 && (recursive || name == "ls" || name == "du" || name == "tree" || name == "df") {
		operands = []string{"."}
	}
	check := s.readable
	if recursive {
		check = s.readableTree
	}
	return !slices.ContainsFunc(operands, func(p string) bool { return !check(p) })
}

// findApproved checks the starting points. find prints names and follows no
// link unless told to.
func (s scope) findApproved(args []string) bool {
	starting := true
	for _, a := range args {
		switch {
		case a == "-L" || a == "-follow" || a == "-files0-from":
			return false
		case a == "-H" || a == "-P":
		case strings.HasPrefix(a, "-") || a == "!" || a == "(":
			starting = false
		case starting && !s.readable(a):
			return false
		}
	}
	return s.readable(".")
}

// git runs git in the command's directory for a question that runs no
// configured program.
func (s scope) git(args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = s.dir
	out, err := cmd.Output()
	return string(out), err
}

// Git operands can be revisions as well as paths. On Windows, a leading
// slash selects the current drive's root even though IsAbs returns false.
func (s scope) gitOperand(a string) bool {
	if !filepath.IsLocal(a) || slices.Contains(strings.Split(filepath.ToSlash(a), "/"), "..") {
		if !s.readable(a) {
			return false
		}
	}
	// "rev:path" names a file too.
	return !secret(a) && !secret(a[strings.LastIndex(a, ":")+1:])
}

// gitApproved reports that git status, log, diff or show would run no program
// that configuration names, and print nothing from outside the workspace or
// from a secret file that is tracked.
func (s scope) gitApproved(sub string, args []string) bool {
	if os.Getenv("GIT_EXTERNAL_DIFF") != "" {
		return false
	}
	worktree := sub == "status" || sub == "diff"
	signatures := sub == "log" || sub == "show"
	for _, a := range args {
		flag, _, _ := strings.Cut(a, "=")
		if len(flag) > 2 && strings.HasPrefix(flag, "--") {
			// git accepts unambiguous abbreviations of long options.
			for _, bad := range []string{"--no-index", "--pathspec-from-file", "--show-signature"} {
				if strings.HasPrefix(bad, flag) {
					return false
				}
			}
		}
		if strings.Contains(a, "%G") || strings.HasPrefix(a, "-O") {
			return false
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if !s.gitOperand(a) {
			return false
		}
	}

	config, err := s.git("config", "--show-scope", "--list", "-z")
	if err != nil {
		return false
	}
	fields := strings.Split(config, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		where := fields[i]
		key, value, _ := strings.Cut(fields[i+1], "\n")
		key = strings.ToLower(key)
		section, _, _ := strings.Cut(key, ".")
		last := key[strings.LastIndex(key, ".")+1:]
		off := value == "false" || value == "true" || value == ""
		switch {
		case key == "core.fsmonitor" && !off,
			key == "diff.external" && sub != "status",
			section == "diff" && (last == "textconv" || last == "command") && sub != "status",
			section == "filter" && (last == "clean" || last == "smudge" || last == "process") && worktree,
			key == "log.showsignature" && signatures && value != "false",
			// Output goes to a pipe, but a repository must not name a pager.
			(key == "core.pager" || section == "pager") && where != "system" && where != "global",
			key == "extensions.partialclone" || section == "remote" && last == "promisor":
			return false
		}
	}

	top, err := s.git("rev-parse", "--show-toplevel")
	if err != nil {
		return true // no work tree: nothing else to read or run
	}
	if resolved, err := filepath.EvalSymlinks(strings.TrimSpace(top)); err != nil || !within(s.root, resolved) {
		return false
	}
	if worktree {
		hook, err := s.git("rev-parse", "--git-path", "hooks/post-index-change")
		if err != nil {
			return false
		}
		path := strings.TrimSpace(hook)
		if !filepath.IsAbs(path) {
			path = filepath.Join(s.dir, path)
		}
		if _, err := os.Stat(path); err == nil {
			return false
		}
	}
	files, err := s.git("ls-files", "-s", "-z", "--", ":/")
	if err != nil {
		return false
	}
	for _, entry := range strings.Split(files, "\x00") {
		mode, path, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		// A submodule is read under its own configuration.
		if strings.HasPrefix(mode, "160000") || sub != "status" && secret(path) {
			return false
		}
	}
	return true
}
