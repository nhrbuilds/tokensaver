package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"tokensaver/internal/hooks"
	"tokensaver/internal/launchpath"
)

// initCommand installs or removes the tokensaver hook or MCP registration
// in an agent's settings.
func initCommand(args []string) error {
	f := flag.NewFlagSet("tokensaver init", flag.ContinueOnError)
	f.Usage = func() {
		fmt.Fprintln(f.Output(), "Usage: tokensaver init --agent claude|codex|gemini|copilot|cursor|opencode|kiro|vibe [--mcp] [--scope user|project] [--uninstall] [--dry-run] [--yes]")
		f.PrintDefaults()
	}
	agent := f.String("agent", "", "claude, codex, gemini, copilot, cursor, opencode, kiro or vibe")
	scope := f.String("scope", "", "user or project (default depends on the agent)")
	uninstall := f.Bool("uninstall", false, "remove the tokensaver entry")
	dryRun := f.Bool("dry-run", false, "print the change without writing")
	yes := f.Bool("yes", false, "apply without prompting")
	mcp := f.Bool("mcp", false, "register the MCP server (condense tool) instead of the command hook")
	show := f.Bool("show", false, "show the integration status of every agent")
	shell := f.Bool("shell", false, "allow MCP clients to run shell commands (--mcp only)")
	if err := parseFlags(f, args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return fmt.Errorf("unexpected init argument %q", f.Arg(0))
	}
	if *shell && !*mcp {
		return errors.New("--shell requires --mcp")
	}
	if *show {
		return initShow()
	}
	switch *agent {
	case "claude", "codex", "vibe", "gemini", "copilot", "cursor", "opencode":
	case "kiro":
		if !*mcp {
			return errors.New("use --agent kiro --mcp for project registration")
		}
	default:
		return errors.New("use --agent claude, codex, gemini, copilot, cursor, opencode, kiro or vibe")
	}
	if *scope == "" {
		// Each agent has one scope that actually works: hooks for codex
		// live in CODEX_HOME, hook settings for claude default to the
		// user profile, MCP registrations are per project except Codex.
		if *mcp {
			*scope = "user"
			if *agent != "codex" {
				*scope = "project"
			}
		} else {
			*scope = "user"
		}
	}
	if *scope != "user" && *scope != "project" {
		return errors.New("scope must be user or project")
	}
	if *mcp {
		if *agent == "vibe" {
			return errors.New("vibe registers MCP servers with `vibe mcp add tokensaver --transport stdio --command <path to tokensaver> serve`; the hook needs no MCP")
		}
		if *agent != "claude" && *agent != "codex" && *agent != "opencode" && *agent != "kiro" {
			return errors.New("--mcp is supported for claude, codex, kiro and opencode")
		}
		return mcpInit(*agent, *scope, *uninstall, *dryRun, *yes, *shell)
	}
	if *agent == "codex" && *scope == "project" {
		return errors.New("codex hooks live in CODEX_HOME; use --scope user")
	}
	if *agent == "vibe" {
		// Vibe keeps hooks in a TOML document, so it has its own merge.
		exe, err := executablePath()
		if err != nil {
			return err
		}
		return vibeInit(*scope, exe, *uninstall, *dryRun, *yes)
	}
	switch *agent {
	case "gemini":
		if *scope == "project" {
			return errors.New("gemini hooks live in ~/.gemini/settings.json; use --scope user")
		}
		return geminiInit(*uninstall, *dryRun, *yes)
	case "copilot":
		return copilotInit(*scope, *uninstall, *dryRun, *yes)
	case "opencode":
		return opencodeInit(*uninstall, *dryRun, *yes)
	case "cursor":
		// Cursor's hooks file format is not verified against a live
		// session; the rules-file path works there today.
		fmt.Println("cursor's hook format is unverified; the rules file works on every cursor build:")
		fmt.Println("  tokensaver rules --agent cursor")
		return nil
	}
	settingsPath, err := settingsFile(*agent, *scope)
	if err != nil {
		return err
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	// Quote the path so settings stay valid when it contains spaces, as
	// Windows install directories often do. Detection in hooks tolerates the
	// quotes, and both bash and cmd.exe keep backslashes literal inside
	// double quotes.
	hookCommand := `"` + exe + `" hook ` + *agent

	settings, err := readSettings(settingsPath)
	if err != nil {
		return err
	}
	var changed bool
	if *uninstall {
		changed = hooks.Uninstall(settings)
	} else {
		changed = hooks.Install(settings, hookCommand)
	}
	if !changed {
		fmt.Println("nothing to do:", settingsPath)
		return nil
	}
	if *dryRun {
		data, _ := json.MarshalIndent(settings, "", "  ")
		fmt.Printf("dry run for %s:\n%s\n", settingsPath, data)
		return nil
	}
	if !*yes && stdinIsTerminal() {
		verb := "Install"
		if *uninstall {
			verb = "Remove"
		}
		fmt.Printf("%s the tokensaver hook in %s? [y/N] ", verb, settingsPath)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := writeSettings(settingsPath, settings); err != nil {
		return err
	}
	if !*uninstall {
		warnBareCommand()
	}
	if *agent == "claude" && !*uninstall {
		// The hook rewrites commands to "tokensaver run …", which matches no
		// default Bash allow rule. Adding "Bash(tokensaver run *)" to
		// permissions.allow would auto-approve EVERY command the agent runs
		// through the wrapper, so it is the user's choice, not ours: without
		// it each rewritten command asks for approval like any new command.
		fmt.Println("Note: rewritten commands may ask for approval. To approve them automatically,")
		fmt.Println(`add "Bash(tokensaver run *)" to permissions.allow in your Claude settings.`)
	}
	return nil
}

// settingsFile resolves the agent settings document without touching it.
func settingsFile(agent, scope string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch {
	case agent == "claude" && scope == "project":
		root, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return filepath.Join(root, ".claude", "settings.json"), nil
	case agent == "claude":
		return filepath.Join(home, ".claude", "settings.json"), nil
	default:
		// Codex reads its hooks from CODEX_HOME when set.
		if dir := os.Getenv("CODEX_HOME"); dir != "" {
			return filepath.Join(dir, "hooks.json"), nil
		}
		return filepath.Join(home, ".codex", "hooks.json"), nil
	}
}

// executablePath resolves this binary to an absolute path with symlinks
// resolved, as agent settings embed it verbatim.
func executablePath() (string, error) {
	exe, err := launchpath.Persistent()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if !filepath.IsAbs(exe) {
		if abs, err := filepath.Abs(exe); err == nil {
			exe = abs
		}
	}
	return exe, nil
}

func readSettings(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	settings, err := decodeSettings(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if h, present := settings["hooks"]; present {
		groups, ok := h.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: expected hooks to be an object", path)
		}
		for _, group := range []string{"PreToolUse", "BeforeTool"} {
			if entry, present := groups[group]; present {
				if _, ok := entry.([]any); !ok {
					return nil, fmt.Errorf("%s: expected hooks.%s to be an array", path, group)
				}
			}
		}
	}
	return settings, nil
}

// UseNumber keeps unrelated settings such as large numeric IDs intact.
func decodeSettings(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var settings map[string]any
	if !json.Valid(data) || decoder.Decode(&settings) != nil || settings == nil {
		return nil, errors.New("not valid JSON settings, expected an object")
	}
	return settings, nil
}

// writeSettings backs up the previous file, writes atomically and keeps the
// document private.
func writeSettings(path string, settings map[string]any) error {
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(path, append(data, '\n')); err != nil {
		return err
	}
	if filepath.Base(path) == "hooks.json" {
		fmt.Println("Note: Codex classifies the rewritten command itself and may prompt before running it.")
		fmt.Println("Note: Codex's unified_exec feature (on by default) does not fire PreToolUse hooks;")
		fmt.Println("      set [features] unified_exec = false in ~/.codex/config.toml (see docs/agents.md).")
		fmt.Println("Note: Codex builds before openai/codex#20527 fire the hook but run the original")
		fmt.Println("      command; the rewrite applies once that change ships.")
	}
	fmt.Println("updated", path)
	return nil
}

var stdinIsTerminal = func() bool {
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err != nil || !os.SameFile(info, null)
}

// warnBareCommand reminds the user that the hook rewrites to the bare
// command "tokensaver run …", which resolves tokensaver through PATH, while
// the hook entry itself carries an absolute path. Without PATH the rewritten
// command fails with 127.
func warnBareCommand() {
	if _, err := exec.LookPath("tokensaver"); err != nil {
		fmt.Println("Warning: rewritten commands call `tokensaver run …`, but tokensaver is not on PATH.")
		fmt.Println("         Install it first, for example with `go install ./cmd/tokensaver`.")
	}
}

func confirm() bool {
	answer, err := readLine()
	answer = strings.TrimSpace(answer)
	return err == nil && (strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"))
}

func readLine() (string, error) {
	var line []byte
	var buf [1]byte
	for {
		n, err := os.Stdin.Read(buf[:])
		if n == 0 || err != nil || buf[0] == '\n' {
			if len(line) > 128 {
				return "", errors.New("answer too long")
			}
			return string(line), err
		}
		// Drain through the newline before asking a second question.
		if len(line) <= 128 {
			line = append(line, buf[0])
		}
	}
}

// writeFileAtomic backs up the previous content, then writes through a
// temp file and rename so a crash never leaves a half-written document.
// Backups are numbered and never overwrite an earlier one, so the first
// install's original survives every later run.
func writeFileAtomic(path string, data []byte) error {
	return writeBackedUp(path, data, 0600)
}

func writeBackedUp(path string, data []byte, mode os.FileMode) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("refusing to replace non-regular file %s", path)
	}
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	if previous, err := os.ReadFile(path); err == nil {
		backup := path + ".bak"
		for i := 1; ; i++ {
			if _, err := os.Lstat(backup); os.IsNotExist(err) {
				break
			} else if err != nil {
				return err
			}
			backup = fmt.Sprintf("%s.bak.%d", path, i)
		}
		b, err := os.OpenFile(backup, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = b.Write(previous)
		if err := errors.Join(err, b.Close()); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tokensaver-settings-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// initShow prints the integration status of every agent: which setup is
// active, which is stale, and which is only verified by documentation.
func initShow() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	report := func(agent, path string) {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Printf("%-9s not installed (%s)\n", agent, path)
			return
		}
		stale := false
		found := false
		for _, command := range hookCommandsIn(data) {
			found = true
			if exe := hookCommandExe(command); exe != "" {
				if _, err := os.Stat(exe); err != nil {
					stale = true
				}
			}
		}
		switch {
		case !found:
			fmt.Printf("%-9s settings present, no tokensaver entry (%s)\n", agent, path)
		case stale:
			fmt.Printf("%-9s stale: the hook points at a missing binary (%s)\n", agent, path)
		default:
			fmt.Printf("%-9s active (%s)\n", agent, path)
		}
	}
	report("claude", filepath.Join(home, ".claude", "settings.json"))
	codexHooks := filepath.Join(home, ".codex", "hooks.json")
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		codexHooks = filepath.Join(dir, "hooks.json")
	}
	report("codex", codexHooks)
	report("gemini", filepath.Join(home, ".gemini", "settings.json"))
	if path, err := copilotHooksFile("user"); err == nil {
		report("copilot", path)
		fmt.Println("          (copilot's rewrite field is verified by documentation, not a live session)")
	}
	if path, err := opencodePluginFile(); err == nil {
		if _, err := os.Stat(path); err == nil {
			fmt.Printf("%-9s active (%s)\n", "opencode", path)
		} else {
			fmt.Printf("%-9s not installed (%s)\n", "opencode", path)
		}
	}
	if path, err := mcpFile("kiro", "project"); err != nil {
		fmt.Printf("%-9s cannot check project MCP settings (%v)\n", "kiro", err)
	} else if hasJSONServer(path, "mcpServers") {
		fmt.Printf("%-9s project MCP entry found (%s)\n", "kiro", path)
	} else {
		fmt.Printf("%-9s no project MCP entry detected (%s)\n", "kiro", path)
	}
	fmt.Printf("%-9s rules file only; the hook format is unverified (tokensaver rules --agent cursor)\n", "cursor")
	return nil
}
