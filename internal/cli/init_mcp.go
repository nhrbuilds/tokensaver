package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// MCP registration. The hook path rewrites commands; the MCP path exposes
// the condense tool directly and works on every agent that speaks MCP,
// including Codex, whose hook support is limited (see docs/agents.md).
// Registrations are per project: claude reads .mcp.json and opencode reads
// opencode.json from the project root, while Codex only reads the config
// in CODEX_HOME, so its entry is per user. The JSON entries are merged
// without touching other servers; the Codex TOML entry is a marked block
// so hand-written config around it is preserved byte for byte.

const (
	mcpMarkerStart = "# tokensaver:start"
	mcpMarkerEnd   = "# tokensaver:end"
	mcpServerName  = "tokensaver"
)

// mcpFile resolves the registration document for one agent and scope
// without reading it. Codex has no project-local MCP config, and claude's
// user-scope registry (~/.claude.json) is a state file this command must
// not rewrite, so those combinations are refused with the working scope.
func mcpFile(agent, scope string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	switch agent {
	case "kiro":
		if scope == "user" {
			return "", errors.New("Kiro MCP setup supports --scope project only")
		}
		return kiroProjectFile(cwd, "settings", "mcp.json")
	case "claude":
		if scope == "user" {
			return "", errors.New("claude keeps user-scope MCP servers in ~/.claude.json; use --scope project")
		}
		return filepath.Join(cwd, ".mcp.json"), nil
	case "opencode":
		if scope == "user" {
			return "", errors.New("opencode keeps global MCP servers in ~/.config/opencode; use --scope project")
		}
		return filepath.Join(cwd, "opencode.json"), nil
	default: // codex
		if scope == "project" {
			return "", errors.New("codex reads MCP servers only from CODEX_HOME; use --scope user")
		}
		if dir := os.Getenv("CODEX_HOME"); dir != "" {
			return filepath.Join(dir, "config.toml"), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".codex", "config.toml"), nil
	}
}

// Kiro nests its project settings and steering in subdirectories. Avoid
// reading or updating another workspace through a linked settings path.
func kiroProjectFile(root, subdir, name string) (string, error) {
	path := root
	for _, part := range []string{".kiro", subdir, name} {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing linked Kiro project path %s", path)
		}
		if part == name && !info.Mode().IsRegular() {
			return "", fmt.Errorf("expected regular Kiro settings file at %s", path)
		}
	}
	return path, nil
}

// installMCP adds, refreshes or removes the tokensaver MCP entry and
// returns the resulting document for --dry-run. It reports changed=false
// when the file already has exactly the wanted state. shell decides whether
// the server allows command execution; it is the user's explicit choice.
func installMCP(path, agent string, uninstall, shell bool) (result []byte, changed bool, err error) {
	switch agent {
	case "codex":
		return installMCPTOML(path, uninstall, shell)
	default:
		return installMCPJSON(path, agent, uninstall, shell)
	}
}

// mcpJSONEntry is the value one agent stores under its server map.
func mcpJSONEntry(agent, exe string, shell bool) any {
	args := []string{exe, "serve"}
	if agent == "kiro" {
		args = append(args, "--inspect", "--no-cache")
	}
	if shell {
		args = append(args, "--allow-shell")
	}
	if agent == "opencode" {
		return map[string]any{
			"type":    "local",
			"command": args,
			"enabled": true,
		}
	}
	return map[string]any{
		"command": exe,
		"args":    args[1:],
	}
}

// mcpJSONKey is the top-level map that holds MCP servers.
func mcpJSONKey(agent string) string {
	if agent == "opencode" {
		return "mcp"
	}
	return "mcpServers"
}

// Keep existing flat OpenCode registrations in place. New profiles use
// the same nested map as config, including when a document is empty.
func mcpServerMap(doc map[string]any, key string) (map[string]any, error) {
	child := func(m map[string]any, k string) (map[string]any, error) {
		if _, ok := m[k]; !ok {
			m[k] = map[string]any{}
		}
		v, ok := m[k].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected an object at %s", k)
		}
		return v, nil
	}
	m, err := child(doc, key)
	if err != nil || key != "mcp" {
		return m, err
	}
	if _, nested := m["servers"]; nested {
		if _, flat := m[mcpServerName]; flat {
			return nil, errors.New("ambiguous OpenCode MCP registrations")
		}
	} else if len(m) > 0 {
		return m, nil
	}
	return child(m, "servers")
}

func managedEntry(agent, exe string, value any) bool {
	m, _ := value.(map[string]any)
	path, _ := m["command"].(string)
	if args, ok := m["command"].([]any); ok && len(args) > 0 {
		path, _ = args[0].(string)
	}
	if path != exe && filepath.Base(path) != "tokensaver" && filepath.Base(path) != "tokensaver.exe" {
		return false
	}
	return jsonEqual(value, mcpJSONEntry(agent, path, false)) || jsonEqual(value, mcpJSONEntry(agent, path, true))
}

func installMCPJSON(path, agent string, uninstall, shell bool) ([]byte, bool, error) {
	doc := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if doc, err = decodeSettings(data); err != nil {
			return nil, false, fmt.Errorf("%s: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, false, err
	}
	servers, err := mcpServerMap(doc, mcpJSONKey(agent))
	if err != nil {
		return nil, false, err
	}
	exe, err := executablePath()
	if err != nil {
		return nil, false, err
	}
	existing, exists := servers[mcpServerName]
	if exists && !managedEntry(agent, exe, existing) {
		return nil, false, fmt.Errorf("%s contains a custom tokensaver entry; leave it in place or edit it manually", path)
	}
	if uninstall {
		if !exists {
			return nil, false, nil
		}
		delete(servers, mcpServerName)
		if len(servers) == 0 {
			key := mcpJSONKey(agent)
			parent, _ := doc[key].(map[string]any)
			if agent == "opencode" {
				delete(parent, "servers")
			}
			if len(parent) == 0 {
				delete(doc, key)
			}
		}
	} else {
		want := mcpJSONEntry(agent, exe, shell)
		if jsonEqual(existing, want) {
			return nil, false, nil
		}
		servers[mcpServerName] = want
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return append(data, '\n'), true, nil
}

func jsonEqual(a, b any) bool {
	ab, aerr := json.Marshal(a)
	bb, berr := json.Marshal(b)
	return aerr == nil && berr == nil && string(ab) == string(bb)
}

// installMCPTOML keeps the Codex config intact outside the marked block.
// An unmarked [mcp_servers.tokensaver] table means the user edited the
// entry by hand: an identical entry is a no-op, a different one is refused.
func installMCPTOML(path string, uninstall, shell bool) ([]byte, bool, error) {
	exe, err := executablePath()
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data = nil
	} else if err != nil {
		return nil, false, err
	}
	var parsed map[string]any
	if err := toml.Unmarshal(data, &parsed); err != nil {
		return nil, false, fmt.Errorf("%s is not valid TOML: %w", path, err)
	}
	text := string(data)
	tables, _ := parsed["mcp_servers"].(map[string]any)
	// Never treat markers embedded in a value, an edited block, or an
	// unrelated table between comments as permission to delete it.
	start, end, offset := -1, -1, 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		switch strings.TrimRight(line, "\r\n") {
		case mcpMarkerStart:
			if start >= 0 {
				return nil, false, fmt.Errorf("duplicate tokensaver markers in %s", path)
			}
			start = offset
		case mcpMarkerEnd:
			if start < 0 || end >= 0 {
				return nil, false, fmt.Errorf("unmatched tokensaver markers in %s", path)
			}
			end = offset + len(line)
		}
		offset += len(line)
	}
	if start >= 0 {
		if end < 0 {
			return nil, false, fmt.Errorf("missing %q in %s", mcpMarkerEnd, path)
		}
		entry, _ := tables[mcpServerName].(map[string]any)
		old, _ := entry["command"].(string)
		block := strings.TrimSuffix(strings.ReplaceAll(text[start:end], "\r\n", "\n"), "\n")
		owned := old == exe || filepath.Base(old) == "tokensaver" || filepath.Base(old) == "tokensaver.exe"
		matches := func(enabled bool) bool { return block == strings.TrimSuffix(mcpTOMLBlock(old, enabled), "\n") }
		if !owned || len(entry) != 2 || (!matches(false) && !matches(true)) {
			return nil, false, fmt.Errorf("custom or invalid tokensaver block in %s, review it manually", path)
		}
		replacement := ""
		if !uninstall {
			replacement = mcpTOMLBlock(exe, shell)
			if block == strings.TrimSuffix(replacement, "\n") {
				return nil, false, nil
			}
		}
		out := text[:start] + replacement + text[end:]
		if strings.TrimSpace(out) == "" {
			out = ""
		}
		return []byte(out), true, nil
	}
	if _, exists := tables[mcpServerName]; exists {
		if uninstall {
			return nil, false, fmt.Errorf("%s has an unmarked [mcp_servers.%s] table; remove it by hand", path, mcpServerName)
		}
		same, err := mcpTOMLEntryMatches(path, exe, shell)
		if err != nil {
			return nil, false, err
		}
		if same {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("%s already has a hand-written [mcp_servers.%s] table with different settings; update or remove it by hand", path, mcpServerName)
	}
	if uninstall {
		return nil, false, nil
	}
	block := mcpTOMLBlock(exe, shell)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text + "\n" + block), true, nil
}

func mcpTOMLBlock(exe string, shell bool) string {
	args := strconv.Quote("serve")
	if shell {
		args += ", " + strconv.Quote("--allow-shell")
	}
	return mcpMarkerStart + "\n" +
		"[mcp_servers." + mcpServerName + "]\n" +
		"command = " + strconv.Quote(exe) + "\n" +
		"args = [" + args + "]\n" +
		mcpMarkerEnd + "\n"
}

// mcpTOMLEntryMatches reports whether the existing [mcp_servers.tokensaver]
// table launches the same executable with the same arguments. Only the
// fields tokensaver sets are compared; extra keys such as env or a startup
// timeout do not block the registration.
func mcpTOMLEntryMatches(path, exe string, shell bool) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return false, fmt.Errorf("%s is not valid TOML: %w", path, err)
	}
	servers, _ := doc["mcp_servers"].(map[string]any)
	entry, _ := servers[mcpServerName].(map[string]any)
	if entry == nil {
		return false, nil
	}
	if got, _ := entry["command"].(string); got != exe {
		return false, nil
	}
	raw, _ := entry["args"].([]any)
	var args []string
	for _, a := range raw {
		if s, ok := a.(string); ok {
			args = append(args, s)
		}
	}
	want := []string{"serve"}
	if shell {
		want = append(want, "--allow-shell")
	}
	return len(args) == len(raw) && slices.Equal(args, want), nil
}

// mcpInit applies the registration change for one agent after the usual
// dry-run and prompt gates. The document is validated before anything is
// written: installMCP parses the existing file first.
func mcpInit(agent, scope string, uninstall, dryRun, yes, shell bool) error {
	path, err := mcpFile(agent, scope)
	if err != nil {
		return err
	}
	if !shell && !uninstall && !yes && stdinIsTerminal() {
		fmt.Print("Allow MCP clients to run shell commands through tokensaver (condense shell op)? [y/N] ")
		shell = confirm()
	}
	result, changed, err := installMCP(path, agent, uninstall, shell)
	if err != nil {
		return err
	}
	if !changed {
		fmt.Println("nothing to do:", path)
		return nil
	}
	if agent == "codex" {
		var doc map[string]any
		if err := toml.Unmarshal(result, &doc); err != nil {
			return fmt.Errorf("refusing invalid Codex configuration: %w", err)
		}
	} else if !json.Valid(result) {
		return errors.New("refusing invalid MCP settings")
	}
	if !uninstall && len(result) == 0 {
		return errors.New("refusing empty MCP registration")
	}
	if dryRun {
		fmt.Printf("dry run for %s:\n%s\n", path, result)
		return nil
	}
	if !yes && stdinIsTerminal() {
		verb := "Register tokensaver's MCP server in"
		if uninstall {
			verb = "Remove tokensaver's MCP server from"
		}
		fmt.Printf("%s %s? [y/N] ", verb, path)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := writeFileAtomic(path, result); err != nil {
		return err
	}
	fmt.Println("updated", path)
	if !uninstall {
		switch agent {
		case "claude":
			fmt.Println("Note: Claude Code picks up .mcp.json on its next start in this directory.")
		case "codex":
			fmt.Println("Note: restart Codex to load the MCP server.")
		case "kiro":
			fmt.Println("Start a new Kiro CLI session in this project. Agents must load workspace MCP settings.")
		case "opencode":
			fmt.Println("Note: restart opencode to load the MCP server.")
		}
	}
	return nil
}
