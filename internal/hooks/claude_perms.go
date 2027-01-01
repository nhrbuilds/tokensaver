package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// managedDirs hold the administrator's managed-settings.json on Linux, macOS
// and Windows.
var managedDirs = []string{
	"/etc/claude-code",
	"/Library/Application Support/ClaudeCode",
	`C:\Program Files\ClaudeCode`,
}

// ClaudeDenies reports whether a Claude Code settings file's permissions
// deny or ask rules cover command. Claude evaluates those rules against the
// command it is about to run; a rewritten command would escape them, so the
// original must run as typed.
func ClaudeDenies(command string) bool {
	for _, f := range claudeSettingsFiles() {
		if coveredByRules(f, command) {
			return true
		}
	}
	return false
}

// claudeSettingsFiles lists every settings file that may hold a rule for this
// session. The hook runs in the shell's current directory, which can be below
// the project, and Claude keeps settings.local.json at the repository root, so
// the project directory, the working directory and all their parents count.
// Reading a file Claude ignores only leaves a command as typed.
func claudeSettingsFiles() []string {
	var claudeDirs []string
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		claudeDirs = append(claudeDirs, d)
	}
	if home, err := os.UserHomeDir(); err == nil {
		claudeDirs = append(claudeDirs, filepath.Join(home, ".claude"))
	}
	starts := []string{os.Getenv("CLAUDE_PROJECT_DIR")}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	seen := map[string]bool{}
	for _, dir := range starts {
		for dir != "" && !seen[dir] {
			seen[dir] = true
			claudeDirs = append(claudeDirs, filepath.Join(dir, ".claude"))
			if main := mainCheckout(dir); main != "" {
				claudeDirs = append(claudeDirs, filepath.Join(main, ".claude"))
			}
			if parent := filepath.Dir(dir); parent != dir {
				dir = parent
			}
		}
	}
	var files []string
	for _, d := range claudeDirs {
		files = append(files,
			filepath.Join(d, "settings.json"),
			filepath.Join(d, "settings.local.json"))
	}
	for _, d := range managedDirs {
		files = append(files, filepath.Join(d, "managed-settings.json"))
		dropIns, _ := filepath.Glob(filepath.Join(d, "managed-settings.d", "*.json"))
		files = append(files, dropIns...)
	}
	return files
}

// mainCheckout returns the main repository root when dir is the root of a
// linked git worktree, whose local settings Claude keeps there.
func mainCheckout(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, ".git"))
	if err != nil {
		return ""
	}
	gitdir, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return ""
	}
	root, _, ok := strings.Cut(filepath.ToSlash(gitdir), "/.git/worktrees/")
	if !ok {
		return ""
	}
	return filepath.FromSlash(root)
}

// coveredByRules reads one settings file and reports whether any Bash rule
// in permissions.deny or permissions.ask matches command.
func coveredByRules(path, command string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var settings struct {
		Permissions struct {
			Deny []string `json:"deny"`
			Ask  []string `json:"ask"`
		} `json:"permissions"`
	}
	if json.Unmarshal(data, &settings) != nil {
		return false
	}
	for _, rule := range append(settings.Permissions.Deny, settings.Permissions.Ask...) {
		if bashRuleMatches(rule, command) {
			return true
		}
	}
	return false
}

// bashRuleMatches compares one rule such as "Bash(git push *)" or
// "Bash(* --no-verify)" with a command. "*" matches any text, and the rule
// may match the whole command or a prefix that ends at a word boundary. A
// trailing ":*" or " *" therefore also covers the bare command. "Bash" and
// "Bash(*)" cover everything. Anything that is not a Bash rule does not
// constrain shell commands.
func bashRuleMatches(rule, command string) bool {
	if rule == "Bash" {
		return true
	}
	if !strings.HasPrefix(rule, "Bash(") || !strings.HasSuffix(rule, ")") {
		return false
	}
	p := strings.TrimSpace(rule[len("Bash(") : len(rule)-1])
	if p == "" {
		return false
	}
	// ":*" is a wildcard only at the end; any other colon is literal.
	if rest, ok := strings.CutSuffix(p, ":*"); ok {
		p = rest
	} else if rest, ok := strings.CutSuffix(p, " *"); ok {
		p = rest
	}
	p = strings.TrimSpace(p)
	if p == "" || p == "*" {
		return true
	}
	parts := strings.Split(p, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	re, err := regexp.Compile(`(?s)^` + strings.Join(parts, ".*") + `(?:\s.*)?$`)
	// A pattern that cannot be compiled leaves the command as typed.
	return err != nil || re.MatchString(command)
}
