package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"tokensaver/internal/filters"
	"tokensaver/internal/hooks"
	"tokensaver/internal/rewrite"
)

// hookAgents are the agents with a hook adapter.
var hookAgents = map[string]bool{
	"claude": true, "codex": true, "vibe": true,
	"gemini": true, "cursor": true, "copilot": true,
}

// A hook runs separately from the command it rewrites. Pass only the
// adapter name in the wrapper's argv so nested processes cannot inherit it.
const hookMarker = "--hook-agent="

func markedCommand(args []string) (string, []string, error) {
	if len(args) < 2 || args[1] != "--" || !strings.HasPrefix(args[0], hookMarker) {
		return "", args, nil
	}
	agent := strings.TrimPrefix(args[0], hookMarker)
	if !hookAgents[agent] && agent != "opencode" {
		return "", nil, errors.New("unknown hook agent")
	}
	return agent, args[2:], nil
}

// hookCommand reads one hook payload on stdin and prints the rewritten
// command. Every path exits 0. Most agents receive silence when there is no
// rewrite or anything goes wrong; Gemini and Cursor require a JSON document
// on every path, and Copilot denies the tool call on a non-zero exit, so the
// exit-0 rule matters most there.
func hookCommand(args []string) error {
	if len(args) != 1 || !hookAgents[args[0]] {
		return errors.New("usage: tokensaver hook claude|codex|vibe|gemini|cursor|copilot")
	}
	agent := args[0]
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		return printNoRewrite(agent)
	}
	command, toolInput, ok := hooks.ParsePayload(agent, data)
	if !ok {
		return printNoRewrite(agent)
	}
	if hooks.Off() || hooks.Excluded(os.Getenv("TOKENSAVER_HOOK_EXCLUDE"), command) {
		return printNoRewrite(agent)
	}
	o := rewriteOptionsFor(agent)
	o.Workspace, o.Dir = hooks.Dirs(data, toolInput)
	cmd, ok := rewrite.CommandWith(projectRegistryForFilters(), command, o)
	if !ok {
		return printNoRewrite(agent)
	}
	fmt.Println(string(hooks.Output(agent, cmd, toolInput)))
	return nil
}

// printNoRewrite emits the agent's no-op reply, if it has one.
func printNoRewrite(agent string) error {
	if out := hooks.NoRewriteOutput(agent); out != nil {
		fmt.Println(string(out))
	}
	return nil
}

// rewriteOptionsFor builds the rewrite options for one agent: the user's
// exclusion list, and a permission guard. Claude's deny and ask rules are
// readable, so they are honored directly. For every other agent the rules
// cannot be read, so mutating commands run as typed unless the user opted in.
// Cursor and Codex apply a rewrite only with an "allow" reply, so they get one
// for read-only commands alone.
func rewriteOptionsFor(agent string) rewrite.Options {
	o := rewrite.DefaultOptions()
	if hookAgents[agent] || agent == "opencode" {
		o.Prefix = hookRunPrefix(o.Prefix) + hookMarker + agent + " -- "
	}
	o.Exclude = hooks.LoadExclusions()
	if agent == "claude" {
		o.DenyCheck = hooks.ClaudeDenies
		o.ReadDenied = hooks.ClaudeReadDenied()
	} else if !hooks.MutatingEnabled() {
		o.NoMutating = true
	}
	o.ReadOnlyOnly = agent == "cursor" || agent == "codex"
	return o
}

// ownExecutable resolves this binary; tests replace it.
var ownExecutable = executablePath

// hookRunPrefix keeps a hook's wrapped command on this binary. The bare
// prefix resolves through PATH, and an older tokensaver found there cannot
// parse the hook marker. A test binary, or a path that double quotes could
// not hold literally, keeps the given prefix.
func hookRunPrefix(prefix string) string {
	if prefix != rewrite.Prefix {
		return prefix
	}
	exe, err := ownExecutable()
	if err != nil {
		return prefix
	}
	if name := strings.ToLower(filepath.Base(exe)); name != "tokensaver" && name != "tokensaver.exe" {
		return prefix
	}
	special := "\"$`\r\n"
	if runtime.GOOS != "windows" {
		special += `\`
	}
	if strings.ContainsAny(exe, special) {
		return prefix
	}
	found, err := exec.LookPath("tokensaver")
	if err != nil {
		return prefix
	}
	mine, errMine := os.Stat(exe)
	other, errOther := os.Stat(found)
	if errMine != nil || errOther != nil || os.SameFile(mine, other) {
		return prefix
	}
	return `"` + exe + `" run `
}

// rewriteCommand prints the rewritten form of one command, or exits 1 with no
// output when the command should stay untouched.
func rewriteCommand(args []string) error {
	agent, args, err := markedCommand(args)
	if err != nil {
		return err
	}
	if agent == "" && len(args) > 0 && args[0] == "--" {
		args = args[1:]
	}
	if len(args) == 0 {
		return errors.New("usage: tokensaver rewrite -- \"COMMAND\"")
	}
	command := strings.Join(args, " ")
	// The rewrite command and the OpenCode plugin share the hook guards:
	// the kill switch, the PATH-aware prefix, the exclusion list and the
	// no-mutating rule.
	if hooks.Off() {
		return &ExitError{Code: 1}
	}
	o := rewriteOptionsFor(agent)
	cmd, ok := rewrite.CommandWith(projectRegistryForFilters(), command, o)
	if !ok {
		return &ExitError{Code: 1}
	}
	fmt.Println(cmd)
	return nil
}

// projectRegistryForFilters builds the filter registry for the working
// directory, the same way run does. Problems are reported nowhere on the
// hook path and only verbosely elsewhere.
func projectRegistryForFilters() *filters.Registry {
	root, err := os.Getwd()
	if err != nil {
		return filters.BuiltinRegistry()
	}
	return registryAt(root)
}

func registryAt(root string) *filters.Registry {
	home, err := os.UserHomeDir()
	if err != nil {
		return filters.BuiltinRegistry()
	}
	return filters.New(filters.Options{
		ProjectDir: root,
		UserFile:   filepath.Join(home, ".tokensaver", "filters.toml"),
		Trust:      filters.Trust{Dir: filepath.Join(home, ".tokensaver", "trust")},
	})
}
