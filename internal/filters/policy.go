package filters

import (
	"path/filepath"
	"strings"
	"tokensaver/internal/lazyre"
)

// rule is one verbose command family that falls back to the generic
// condenser when no filter matches. subs limits wrapping to listed
// subcommands, valueFlags are leading flags that consume the next argument,
// and detail flags ask for output tokensaver must not touch.
type rule struct {
	subs       []string
	valueFlags []string
	detail     []string
}

var generic = map[string]rule{
	// listings and searches
	"ls":   {},
	"tree": {},
	"find": {},
	"grep": {detail: []string{"-c", "--count", "-l", "--files-with-matches", "-q", "--quiet", "--silent"}},
	"rg":   {detail: []string{"-c", "--count", "-l", "--files-with-matches", "-q", "--quiet", "--silent"}},
	// builders
	"make":  {},
	"cmake": {},
	"ninja": {},
	// A fuzz run reports progress until it is stopped, so it must stream.
	"go":    {subs: []string{"build", "test", "vet", "mod", "get"}, valueFlags: []string{"-C"}, detail: []string{"-fuzz", "--fuzz", "-test.fuzz", "--test.fuzz"}},
	"cargo": {subs: []string{"build", "test", "check", "clippy", "fetch"}, valueFlags: []string{"--manifest-path", "--target", "--target-dir", "--color", "-p", "--package"}},
	// package managers. Script runners are excluded because they often start
	// a long-running server whose output must stream.
	"npm":    {subs: []string{"install", "ci", "test", "audit"}, valueFlags: []string{"--prefix", "-w", "--workspace"}},
	"yarn":   {subs: []string{"install", "test"}, valueFlags: []string{"--cwd"}},
	"pnpm":   {subs: []string{"install", "test"}, valueFlags: []string{"-C", "--dir"}},
	"pip":    {subs: []string{"install", "list"}},
	"pip3":   {subs: []string{"install", "list"}},
	"poetry": {subs: []string{"install"}},
	"mvn":    {subs: []string{"test", "package", "install", "verify", "compile"}},
	"gradle": {subs: []string{"test", "build", "assemble", "check"}},
	"dotnet": {subs: []string{"build", "test", "restore"}},
	// test runners
	"pytest":  {},
	"jest":    {},
	"vitest":  {},
	"mocha":   {},
	"rspec":   {},
	"phpunit": {},
	"ctest":   {},
	// linters and type checkers
	"golangci-lint": {},
	"eslint":        {},
	"flake8":        {},
	"ruff":          {},
	"mypy":          {},
	"pylint":        {},
	"rubocop":       {},
	"staticcheck":   {},
	"shellcheck":    {},
	"tsc":           {},
	"prettier":      {},
	"stylelint":     {},
	"yamllint":      {},
	"markdownlint":  {},
	"hadolint":      {},
	"biome":         {},
	"bandit":        {},
	// containers and clusters
	"docker":  {subs: []string{"build", "ps", "images", "logs"}, valueFlags: []string{"-H", "--host", "--context", "--config"}, detail: []string{"-f", "--follow"}},
	"kubectl": {subs: []string{"get", "describe", "logs", "top"}, valueFlags: []string{"-n", "--namespace", "--context", "--kubeconfig", "--cluster", "--user", "--token", "-s", "--server"}, detail: []string{"-o", "--output", "-f", "--follow"}},
	// only the read-only git commands that are verbose by default
	"git": {
		subs:       []string{"status", "log", "diff", "show"},
		valueFlags: []string{"-C", "-c", "--git-dir", "--work-tree", "--namespace", "--exec-path"},
		detail:     []string{"-p", "--patch", "--full-diff", "--raw", "--numstat", "--name-only", "--name-status", "--porcelain", "--short", "-s", "-z"},
	},
}

// interactive commands are never wrapped: their output is a session, not a
// result, and buffering it would change how they behave.
var interactive = map[string]bool{
	"vim": true, "vi": true, "nvim": true, "emacs": true, "nano": true, "pico": true, "ed": true,
	"less": true, "more": true, "man": true, "info": true,
	"top": true, "htop": true, "btop": true, "atop": true, "watch": true,
	"ssh": true, "telnet": true, "ftp": true, "sftp": true, "su": true, "passwd": true,
	"mysql": true, "psql": true, "sqlite3": true, "mongo": true, "mongosh": true, "redis-cli": true,
	"python": true, "python3": true, "node": true, "irb": true, "ghci": true, "lua": true,
	"gdb": true, "lldb": true, "tmux": true, "screen": true, "fzf": true,
	"dialog": true, "whiptail": true, "crontab": true, "visudo": true, "sudoedit": true,
}

// mutatingGit lists the git subcommands that change refs, the index or the
// working tree. An agent whose permission rules tokensaver cannot read must
// approve these commands as typed, so they are never auto-rewritten.
var mutatingGit = map[string]bool{
	"add": true, "commit": true, "push": true, "pull": true, "fetch": true,
	"merge": true, "rebase": true, "cherry-pick": true, "revert": true,
	"reset": true, "restore": true, "checkout": true, "switch": true,
	"stash": true, "apply": true, "am": true, "rm": true, "mv": true,
	"tag": true, "branch": true, "clean": true, "update-index": true,
}

// Mutating reports whether argv changes repository state. Only git is
// covered: it is the one family whose read-only and mutating forms share a
// command word, and the one agents guard with permission rules.
func Mutating(argv []string) bool {
	if len(argv) < 2 || baseName(argv[0]) != "git" {
		return false
	}
	sub := subcommand(argv[1:], generic["git"].valueFlags)
	return mutatingGit[sub]
}

// Decision explains what tokensaver would do with one command.
type Decision struct {
	// Unclassified is a noninteractive command without a rule or filter.
	// Only an explicit run may try reversible packing. Never auto-wrap it.
	Unclassified bool
	// Filter is the first matching filter, if any.
	Filter *Entry
	// Generic is true when the command belongs to a verbose family.
	Generic bool
	// Wrap is true when tokensaver run should execute the command.
	Wrap bool
	// Reason explains the outcome for humans and tests.
	Reason string
}

// Decide resolves one command given as already separated words.
func (r *Registry) Decide(argv []string) Decision {
	if len(argv) == 0 {
		return Decision{Reason: "no command"}
	}
	words := make([]string, len(argv))
	copy(words, argv)
	words[0] = baseName(words[0])
	name := words[0]
	if name == "tokensaver" {
		return Decision{Reason: "already wrapped"}
	}
	if interactive[name] {
		return Decision{Reason: "interactive command"}
	}
	family, known := generic[name]
	if known && hasDetail(words[1:], family.detail) {
		return Decision{Reason: "detail flag asks for exact output"}
	}
	if e := r.Match(strings.Join(words, " ")); e != nil {
		return Decision{Filter: e, Wrap: true, Reason: "filter " + e.Name + " (" + e.Source + ")"}
	}
	if !known {
		return Decision{Unclassified: true, Reason: "no filter and not a verbose command family"}
	}
	if subcommandAllowed(words, family) {
		return Decision{Generic: true, Wrap: true, Reason: "verbose command family"}
	}
	return Decision{Reason: "subcommand is not a verbose family"}
}

func baseName(arg string) string {
	name := filepath.Base(arg)
	if len(name) > 4 && strings.EqualFold(name[len(name)-4:], ".exe") {
		name = name[:len(name)-4]
	}
	return name
}

func subcommandAllowed(words []string, r rule) bool {
	if r.subs == nil {
		return true
	}
	sub := subcommand(words, r.valueFlags)
	for _, s := range r.subs {
		if s == sub {
			return true
		}
	}
	return false
}

// subcommand returns the first argument that is not a flag, skipping the
// value of a known leading flag such as kubectl -n NAME.
func subcommand(words []string, valueFlags []string) string {
	args := words[1:]
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return a
		}
		if strings.Contains(a, "=") {
			continue
		}
		for _, f := range valueFlags {
			if a == f {
				i++
				break
			}
		}
	}
	return ""
}

// hasDetail matches a flag exactly, as --flag=value, or inside a cluster of
// single-letter flags such as -np.
func hasDetail(args, flags []string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
			if len(f) == 2 && f[0] == '-' && f[1] != '-' && len(a) > 2 && a[0] == '-' && a[1] != '-' && strings.ContainsRune(a[1:], rune(f[1])) {
				return true
			}
		}
	}
	return false
}

// duration matches the DURATION argument of `timeout`: "30", "1.5m", "2h".
var duration = lazyre.New(`^[0-9]+(\.[0-9]+)?[smhd]?$`)

// Effective returns the words that identify the command behind leading
// assignments and wrappers such as env, timeout or command, together with
// the index of the first such word. sudo is deliberately not a wrapper: it
// may not resolve tokensaver on its own PATH and would run the filter as
// root, so a sudo command stays exactly as written.
func Effective(words []string) (argv []string, first int) {
	i := 0
	for i < len(words) {
		w := words[i]
		if isAssignment(w) {
			i++
			continue
		}
		switch baseName(w) {
		case "env":
			i = skipEnv(words, i)
		case "timeout":
			i = skipTimeout(words, i)
		case "command", "time", "nohup":
			i++
		default:
			return words[i:], i
		}
	}
	return words[i:], i
}

// skipEnv consumes env and its option flags so the command behind them is
// visible: "env -i -u X FOO=1 make" is make.
func skipEnv(words []string, i int) int {
	i++
	for i < len(words) {
		f := words[i]
		switch {
		case f == "-i" || f == "-0" || f == "--ignore-environment" || f == "--null" || f == "--":
			i++
		case f == "-u" || f == "--unset" || f == "-C" || f == "--chdir" || f == "-S" || f == "--split-string":
			i = min(i+2, len(words))
		case strings.HasPrefix(f, "--unset=") || strings.HasPrefix(f, "--chdir=") || strings.HasPrefix(f, "--split-string="):
			i++
		default:
			return i
		}
	}
	return i
}

// skipTimeout consumes timeout, its option flags and its duration argument so
// the command behind them is visible: "timeout -k 1 30 make" is make.
func skipTimeout(words []string, i int) int {
	i++
	for i < len(words) {
		f := words[i]
		if strings.HasPrefix(f, "-") && f != "-" {
			if f == "-k" || f == "--kill-after" || f == "-s" || f == "--signal" {
				i = min(i+2, len(words))
			} else {
				i++
			}
			continue
		}
		if duration.MatchString(f) {
			i++
		}
		break
	}
	return i
}

func isAssignment(w string) bool {
	eq := strings.IndexByte(w, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := w[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}
