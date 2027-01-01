package analyze

import (
	"fmt"
	"strings"
	"tokensaver/internal/lazyre"
)

// gitValueFlags are the leading git flags that consume the next argument, so
// the subcommand is the first bare word after them. They mirror the policy's
// valueFlags for git.
var gitValueFlags = map[string]bool{
	"-C": true, "-c": true, "--git-dir": true, "--work-tree": true,
	"--namespace": true, "--exec-path": true,
}

// gitSubcommand returns the git subcommand for a plain invocation, or "" when
// the leading flags are not understood.
func gitSubcommand(argv []string) string {
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		if !strings.HasPrefix(a, "-") {
			return a
		}
		if strings.Contains(a, "=") {
			continue
		}
		if gitValueFlags[a] {
			i++
		}
	}
	return ""
}

// planGit recognizes "git status" and "git log". Only those two read-only git
// commands are verbose by the policy, and the analyzer reduces their human text
// without injecting a flag: the console output stays the recall source. A log
// shaped by an output-formatting flag is left exactly as written.
func planGit(argv []string) (Plan, bool) {
	if baseName(argv[0]) != "git" {
		return Plan{}, false
	}
	switch gitSubcommand(argv) {
	case "status":
		// A detail flag asks for a machine-readable or short form the
		// grouping would destroy; the command is left exactly as written.
		if hasFlag(argv, "-s", "--short", "--porcelain", "-z", "--null") {
			return Plan{}, false
		}
		return Plan{Name: "git-status", Argv: argv, Reduce: reduceGitStatus}, true
	case "log":
		if gitLogFormatted(argv) {
			return Plan{}, false
		}
		return Plan{Name: "git-log", Argv: argv, Reduce: reduceGitLog}, true
	}
	return Plan{}, false
}

// gitLogShape names the flags that change git log's output format. The
// analyzer steps aside for any of them: the structure is what the user asked
// for, and collapsing bodies or a diffstat would delete that content.
var gitLogShape = map[string]bool{
	"-p": true, "-u": true, "--patch": true, "--stat": true, "--shortstat": true,
	"--numstat": true, "--name-only": true, "--name-status": true, "--raw": true,
	"--oneline": true, "--format": true, "--pretty": true, "--graph": true,
	"--dirstat": true, "--summary": true, "--show-signature": true,
	"--log-size": true, "--cc": true, "--combined": true,
}

// gitLogFormatted reports whether argv carries a flag that reshapes the log.
func gitLogFormatted(argv []string) bool {
	for _, a := range argv[1:] {
		name := a
		if i := strings.IndexByte(a, '='); i >= 0 {
			name = a[:i]
		}
		if gitLogShape[name] {
			return true
		}
		// A unified-diff flag with a context count, "-p1" or "-u3".
		if len(a) >= 2 && a[0] == '-' && a[1] != '-' && (name == "-p" || name == "-u" || isFlagWithDigits(a)) {
			return true
		}
	}
	return false
}

// isFlagWithDigits reports whether a short flag carries only digits after a
// single letter, such as "-p1". Such a flag selects a format the analyzer must
// not collapse.
func isFlagWithDigits(a string) bool {
	if len(a) < 3 || a[0] != '-' || a[1] == '-' {
		return false
	}
	if a[1] != 'p' && a[1] != 'u' {
		return false
	}
	for _, c := range a[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// gitStatusGate confirms the output is git status' human form. Anything else
// (porcelain, a short status) is a detail the user asked for and is left alone.
var gitStatusGate = lazyre.New(`(?m)^(On branch |HEAD detached|Changes to be committed:|Changes not staged for commit:|Untracked files:|nothing to commit|no changes added to commit|You are in the middle of)`)

// gitStatusAdvice matches git status' hint lines, which name a follow-up
// command rather than a state: "(use "git add <file>..." to update what will
// be committed)". They are provably non-diagnostic and are dropped.
var gitStatusAdvice = lazyre.New(`^\s*\(use "git .*\)\s*$`)

// reduceGitStatus keeps every state line — the branch, each section header and
// every changed path — and drops only the follow-up advice lines and the blank
// runs they leave behind.
func reduceGitStatus(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !gitStatusGate.MatchString(text) {
		return Result{}
	}
	var out []string
	for _, line := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		if gitStatusAdvice.MatchString(line) {
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	out = collapseBlanks(out)
	if len(out) == 0 {
		return Result{}
	}
	joined := strings.Join(out, "\n")
	return Result{Text: joined, Cut: len(out) < countNonEmpty(strings.Split(text, "\n"))}
}

// collapseBlanks removes repeated blank lines, keeping at most one between
// blocks, so removing the advice lines does not leave gaps.
func collapseBlanks(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if l == "" && len(out) > 0 && out[len(out)-1] == "" {
			continue
		}
		out = append(out, l)
	}
	return out
}

func countNonEmpty(lines []string) int {
	n := 0
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			n++
		}
	}
	return n
}

// gitCommitLine recognizes the default log's commit header, "commit <sha>",
// optionally with decorations. It is applied per line.
var gitCommitLine = lazyre.New(`^commit [0-9a-f]{7,40}`)

// gitLogHeaderLine recognizes the identity lines that follow a commit header.
var gitLogHeaderLine = lazyre.New(`^(Author:|AuthorDate:|Commit:|CommitDate:|Date:|Merge:)`)

// reduceGitLog collapses the default multi-line log to one block per commit:
// the hash, the identity lines and the subject. Bodies are dropped, which is a
// large reduction, so each one leaves its line count in place and the caller
// discloses a way back to the full log through recall. The gate rejects any custom format, so only the default shape is
// touched; a merge subject and decorations are kept verbatim.
func reduceGitLog(raw []byte) Result {
	text := ansiEscape.ReplaceAllString(string(raw), "")
	if !strings.HasPrefix(text, "commit ") && !strings.Contains(text, "\ncommit ") {
		return Result{}
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	var out []string
	commits := 0
	seen := false
	i := 0
	for i < len(lines) {
		line := lines[i]
		if !gitCommitLine.MatchString(line) {
			// Any text before the first commit (a warning) is kept.
			if !seen {
				out = append(out, strings.TrimRight(line, " \t"))
			}
			i++
			continue
		}
		seen = true
		commits++
		out = append(out, strings.TrimRight(line, " \t"))
		i++
		for i < len(lines) && gitLogHeaderLine.MatchString(lines[i]) {
			out = append(out, strings.TrimRight(lines[i], " \t"))
			i++
		}
		for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
			i++
		}
		// The subject is the first message line, dedented to one level so the
		// summary stands out from the identity.
		if i < len(lines) && !gitCommitLine.MatchString(lines[i]) {
			out = append(out, "    "+strings.TrimSpace(lines[i]))
			i++
		}
		// The rest of the block is the body, which recall holds in full.
		// Blank lines around the body only separate it, so they are not counted.
		first, last := i, i
		for ; i < len(lines) && !gitCommitLine.MatchString(lines[i]); i++ {
			if strings.TrimSpace(lines[i]) == "" {
				continue
			}
			if last == first {
				first = i
			}
			last = i + 1
		}
		if last > first {
			out = append(out, fmt.Sprintf("    [%d lines omitted]", last-first))
		}
	}
	if commits == 0 || len(out) == 0 {
		return Result{}
	}
	return Result{Text: strings.Join(out, "\n"), Cut: true}
}
