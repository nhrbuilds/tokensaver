package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	"tokensaver/desktop/companion"
	"tokensaver/internal/hooks"
	"tokensaver/internal/presence"
)

// Configured means a registration exists. Detection never starts a client or
// uses credentials from its settings to probe a server.
type AgentInfo struct {
	Label      string `json:"label"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	Path       string `json:"path"`
	Detail     string `json:"detail"`
	Guide      string `json:"guide"`
	Detected   bool   `json:"detected"`
	Configured bool   `json:"configured"`
	Existing   bool   `json:"existing"`
	Installer  string `json:"installer,omitempty"`
	revision   [32]byte
	CanEnable  bool      `json:"canEnable"`
	Hook       *HookInfo `json:"hook,omitempty"`
}

// HookInfo reports TokenSaver's command hook in a user settings file. The
// hook rewrites shell commands and is separate from the MCP entry. Inspection
// only reads the file. It never runs a hook or returns a hook command line.
type HookInfo struct {
	Status string `json:"status"`
	Path   string `json:"path"`
	Detail string `json:"detail"`
	Repair string `json:"repair,omitempty"`
}

func detectedAgent(command string, locations ...string) bool {
	if _, err := exec.LookPath(command); err == nil {
		return true
	}
	for _, location := range locations {
		if filepath.IsAbs(location) {
			if _, err := os.Stat(location); err == nil {
				return true
			}
		}
	}
	return false
}

// Kiro IDE and CLI share mcp.json. A .kiro directory alone can also
// contain just project settings, so check for each executable separately.
func kiroAgent(home string) AgentInfo {
	installed := func(command, local string) bool {
		if _, err := exec.LookPath(command); err == nil {
			return true
		}
		_, err := exec.LookPath(local)
		return err == nil
	}
	ide := installed("kiro", filepath.Join(home, ".kiro", "Kiro", "kiro"))
	cli := installed("kiro-cli", filepath.Join(home, ".local", "bin", "kiro-cli"))
	name := "Kiro"
	switch {
	case ide && cli:
		name = "Kiro IDE & CLI"
	case ide:
		name = "Kiro IDE"
	case cli:
		name = "Kiro CLI"
	}
	return AgentInfo{
		ID: "kiro", Name: name, Scope: "user", Detected: ide || cli,
		Path: filepath.Join(home, ".kiro", "settings", "mcp.json"),
	}
}

func (a *App) Agents(root string) ([]AgentInfo, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if root != "" {
		root, err = a.Project(root)
		if err != nil {
			return nil, err
		}
	}

	codex := agentSetting("CODEX_HOME", home, ".codex")
	config := agentSetting("XDG_CONFIG_HOME", home, ".config")
	claude := agentSetting("CLAUDE_CONFIG_DIR", home, ".claude")
	claudeFile := filepath.Join(home, ".claude.json")
	if os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		claudeFile = filepath.Join(claude, ".claude.json")
	}
	desktop := AgentInfo{ID: "claude-desktop", Name: "Claude Desktop", Scope: "manual", Detected: detectedAgent("claude-desktop"), Detail: "Merge the profile in Settings → Developer → Edit Config."}
	if appData, err := os.UserConfigDir(); err == nil && (runtime.GOOS == "darwin" || runtime.GOOS == "windows") && filepath.IsAbs(appData) {
		dir := filepath.Join(appData, "Claude")
		desktop.Detected = detectedAgent("claude-desktop", dir)
		if desktop.Detected {
			desktop.Scope = "user"
			desktop.Path = filepath.Join(dir, "claude_desktop_config.json")
			desktop.Detail = ""
		}
	}
	vibe := agentSetting("VIBE_HOME", home, ".vibe")
	copilot := agentSetting("COPILOT_HOME", home, ".copilot")
	clineData := agentSetting("CLINE_DATA_DIR", home, ".cline/data")
	cline := agentSetting("CLINE_MCP_SETTINGS_PATH", clineData, "settings/cline_mcp_settings.json")
	userConfig, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	extensionDir := filepath.Join(userConfig, "Code", "User", "globalStorage", "saoudrizwan.claude-dev")
	_, extensionErr := os.Stat(extensionDir)
	devin := filepath.Join(userConfig, "devin")
	agents := []AgentInfo{
		{ID: "codex", Name: "Codex", Scope: "user", Path: filepath.Join(codex, "config.toml"), Detected: detectedAgent("codex", codex)},
		// Claude Code owns this live state file. Inspect the top-level map only.
		{ID: "claude", Name: "Claude Code", Scope: "manual", Path: claudeFile, Detected: detectedAgent("claude", claude), Detail: "With Claude Code closed, merge the profile into the top-level mcpServers in your user settings. Alternatively, use claude mcp add with --scope user and the profile’s command and arguments."},
		{ID: "opencode", Name: "OpenCode", Scope: "user", Path: filepath.Join(config, "opencode", "opencode.json"), Detected: detectedAgent("opencode", filepath.Join(config, "opencode"), filepath.Join(home, ".opencode"))},
		desktop,
		{ID: "zcode", Name: "ZCode", Scope: "manual", Detected: detectedAgent("zcode", filepath.Join(home, ".zcode", "cli", "config.json")), Detail: "In Settings → MCP Servers, choose User → New → JSON → Full configuration. Paste the profile and save."},
		{ID: "vibe", Name: "Mistral Vibe", Scope: "user", Path: filepath.Join(vibe, "config.toml"), Detected: detectedAgent("vibe", vibe)},
		{ID: "gemini", Name: "Gemini CLI", Scope: "user", Path: filepath.Join(home, ".gemini", "settings.json"), Detected: detectedAgent("gemini", filepath.Join(home, ".gemini", "settings.json"))},
		{ID: "cursor", Name: "Cursor", Scope: "user", Path: filepath.Join(home, ".cursor", "mcp.json"), Detected: detectedAgent("cursor", filepath.Join(home, ".cursor"))},
		{ID: "copilot", Name: "GitHub Copilot CLI", Scope: "user", Path: filepath.Join(copilot, "mcp-config.json"), Detected: detectedAgent("copilot", copilot)},
		{ID: "cline", Name: "Cline CLI", Scope: "user", Path: cline, Detected: detectedAgent("cline", clineData, cline)},
		{ID: "cline-vscode", Name: "Cline for VS Code", Scope: "manual", Detected: extensionErr == nil, Detail: "In the Cline panel, open MCP Servers → Configure → Configure MCP Servers. Merge this profile into the extension’s settings. Cline CLI uses a separate file."},
		{ID: "windsurf", Name: "Windsurf", Scope: "manual", Detected: detectedAgent("windsurf", filepath.Join(home, ".codeium", "windsurf"), filepath.Join(home, ".codeium", "windsurf-next")), Detail: "In Cascade’s MCP menu, choose Open MCP config file. Check for a shared Devin entry first. Merge the profile under mcpServers and refresh."},
		{ID: "antigravity", Name: "Antigravity", Scope: "manual", Path: filepath.Join(home, ".gemini", "config", "mcp_config.json"), Detected: detectedAgent("antigravity") || detectedAgent("agy", filepath.Join(home, ".gemini", "antigravity")), Detail: "Open MCP Servers → Copy Config File Path. Merge the profile into the active mcp_config.json and restart the server."},
		{ID: "vscode", Name: "VS Code", Scope: "manual", Detected: detectedAgent("code", filepath.Join(home, ".vscode")), Detail: "Run MCP: Open User Configuration from the Command Palette and merge the profile into mcp.json."},
		kiroAgent(home),
		{ID: "jetbrains", Name: "JetBrains", Scope: "manual", Detected: detectedAgent("idea", filepath.Join(config, "JetBrains")), Detail: "In AI Assistant settings, open Model Context Protocol and add a local server using the JSON profile."},
		{ID: "devin", Name: "Devin Local & CLI", Scope: "manual", Path: filepath.Join(devin, "mcp_config.json"), Detected: detectedAgent("devin", filepath.Join(devin, "config.json")), Detail: "In Devin Local, open Customize → MCPs → This computer and merge this profile into the active MCP file. Devin CLI shares it and Windsurf may also use it. This local bridge cannot connect Devin Cloud."},
		{ID: "zed", Name: "Zed", Scope: "manual", Detected: detectedAgent("zed", filepath.Join(userConfig, "Zed"), filepath.Join(config, "zed")), Detail: "Open Zed’s user settings JSON and merge the tokensaver entry under context_servers. Check its status in Settings → AI → MCP Servers."},
		{ID: "qwen-code", Name: "Qwen Code", Scope: "user", Path: filepath.Join(home, ".qwen", "settings.json"), Detected: detectedAgent("qwen", filepath.Join(home, ".qwen"))},
		// Only the project .mcp.json is managed. Global setup stays a manual profile.
		{ID: "minimax-code", Name: "MiniMax Code", Scope: "manual", Detected: detectedAgent("mcode", filepath.Join(home, ".minimax-code")), Detail: "Save this profile and merge its mcpServers entry into MiniMax Code’s MCP settings yourself. TokenSaver never edits its global configuration."},
	}

	for i := range agents {
		info := &agents[i]
		info.Label = presence.Label(info.ID)
		if info.ID == "claude" && root == "" {
			info.Installer = claudeInstaller(home)
			if info.Installer != "" {
				info.Detected = true
				info.Scope = "user"
				info.Detail = ""
			}
		}
		if info.ID == "vscode" && info.Detected && root == "" {
			info.Path = filepath.Join(userConfig, "Code", "User", "mcp.json")
			info.Scope = "user"
			info.Detail = ""
		}
		if info.ID == "cline-vscode" && info.Detected && root == "" {
			info.Path = filepath.Join(extensionDir, "settings", "cline_mcp_settings.json")
			info.Scope = "user"
			info.Detail = ""
		}
		if info.ID == "zed" && info.Detected && root == "" {
			dir := filepath.Join(config, "zed")
			if runtime.GOOS == "windows" {
				dir = filepath.Join(userConfig, "Zed")
			}
			info.Path = filepath.Join(dir, "settings.json")
			info.Scope = "user"
			info.Detail = ""
		}
		info.Guide = projectGuides[info.ID]
		if info.Guide == "" {
			info.Guide = info.Detail
		}
		// Cascade can share Devin's MCP file. The file alone doesn't prove
		// Windsurf is installed, so only check it after independent detection.
		if info.ID == "windsurf" && info.Detected {
			info.Path = filepath.Join(devin, "mcp_config.json")
		}
		if root == "" {
			info.inspect("")
			continue
		}
		if relative, ok := projectAgentFiles[info.ID]; ok {
			// A user-wide entry takes precedence over adding a second server.
			user := *info
			user.inspect("")
			if user.Configured || (info.ID == "codex" && !user.CanEnable) {
				*info = user
				info.Scope = "user"
				continue
			}
			info.Scope = "project"
			info.Path = filepath.Join(root, relative)
			info.Detail = ""
		} else if info.ID != "claude-desktop" {
			// A fixed profile must never be auto-installed into global settings.
			info.inspect("")
			if info.Configured {
				info.Scope = "user"
				continue
			}
			info.Path, info.Scope, info.Detail = "", "manual", info.Guide
			info.CanEnable = false
		}
		info.inspect(root)
	}

	// Command hooks are user-wide for both agents, whatever the MCP scope.
	claudeHooks := filepath.Join(claude, "settings.json")
	for i := range agents {
		switch agents[i].ID {
		case "claude":
			agents[i].Hook = agentHookStatus("claude", claudeHooks, claudeHooks == filepath.Join(home, ".claude", "settings.json"))
		case "codex":
			agents[i].Hook = agentHookStatus("codex", filepath.Join(codex, "hooks.json"), true)
		}
	}
	return agents, nil
}

// Project settings files that the desktop can manage directly. Each path
// stays relative to the resolved project root.
var projectAgentFiles = map[string]string{
	"codex": ".codex/config.toml", "claude": ".mcp.json", "opencode": "opencode.json",
	"cursor": ".cursor/mcp.json", "gemini": ".gemini/settings.json", "vibe": ".vibe/config.toml",
	"vscode": ".vscode/mcp.json", "devin": ".devin/mcp_config.local.json",
	"kiro": ".kiro/settings/mcp.json", "qwen-code": ".qwen/settings.json",
	"minimax-code": ".mcp.json",
}

// Fixed profiles are also available when a host starts MCP outside the
// project directory. Clients without a project settings file need manual setup.
var projectGuides = map[string]string{
	"codex":          "Add this block to .codex/config.toml in the trusted project, then reopen it in Codex.",
	"claude":         "Merge this JSON into .mcp.json at the project root. Reopen Claude Code and approve the server.",
	"claude-desktop": "Open Settings → Developer → Edit Config. Merge this JSON into claude_desktop_config.json and restart Claude Desktop.",
	"opencode":       "Merge this JSON into the project’s opencode.json, then restart OpenCode.",
	"zcode":          "In Settings → MCP Servers, choose Workspace → New → JSON → Full configuration. Paste the profile and save.",
	"vibe":           "Append this block to .vibe/config.toml in the trusted project and reopen Vibe.",
	"gemini":         "Merge this JSON into .gemini/settings.json in the project and reopen Gemini CLI.",
	"cursor":         "Merge this JSON into .cursor/mcp.json in the project and refresh Cursor’s MCP settings.",
	"copilot":        "Merge the entry into your Copilot CLI mcp-config.json. All sessions using it can access the selected folder.",
	"cline":          "Merge the entry into Cline CLI’s cline_mcp_settings.json. All sessions using it can access the selected folder.",
	"kiro":           "Merge this JSON into .kiro/settings/mcp.json in the project. Reconnect in Kiro or restart Kiro CLI.",
	"vscode":         "Merge the servers entry into .vscode/mcp.json in the workspace and approve the server.",
	"devin":          "Merge this JSON into .devin/mcp_config.local.json in the project for Devin Local or CLI. Devin Cloud cannot use this computer’s bridge.",
	"zed":            "Merge the context_servers entry in Zed’s settings JSON. All sessions using this entry can access the selected folder.",
	"qwen-code":      "Merge this JSON into .qwen/settings.json in the project and restart Qwen Code.",
	"minimax-code":   "Merge this JSON into .mcp.json at the project root, then reopen the project in MiniMax Code. Claude Code reads the same file.",
}

func agentSetting(key, home, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return filepath.Clean(value)
	}
	return filepath.Join(home, fallback)
}

func (info *AgentInfo) inspect(root string) {
	if info.Path == "" {
		return
	}
	if !filepath.IsAbs(info.Path) {
		info.Path = ""
		info.Scope = "manual"
		info.Detail = "Use the profile in your client settings or configure an absolute settings path."
		return
	}
	if info.ID == "opencode" {
		// A second settings file can silently override an existing registration.
		alt := info.Path + "c"
		if _, err := os.Lstat(alt); !os.IsNotExist(err) {
			info.Path = alt
			info.Scope = "manual"
			info.Detail = "Merge the profile into your existing OpenCode JSONC configuration."
		}
	}
	data, err := readAgentFile(info.Path)
	if err == nil {
		_, info.Configured, err = mergeAgentConfig(info.ID, data, nil)
	}
	if err != nil {
		if info.Detail == "" {
			info.Detail = "Check the settings file and permissions before merging the profile manually."
		}
		return
	}
	if data != nil {
		info.Detected = true
		info.Existing = true
		info.revision = sha256.Sum256(data)
	}
	if info.Configured {
		if info.Detail == "" {
			info.Detail = "TokenSaver MCP entry found. Verify access in the client."
		}
		return
	}
	if info.Scope == "manual" {
		return
	}
	if err := agentInstallProblem(*info, data != nil); err != nil {
		info.Detail = err.Error()
		return
	}
	info.CanEnable = true
	switch {
	case root == "":
		info.Detail = "Uses the tray to register and inspect each working folder automatically."
		if info.ID == "claude-desktop" {
			info.Detail = "Uses the workspace reported by Claude Desktop or a previously registered project."
		}
	case info.Scope == "user":
		info.Detail = "All sessions can read and inspect the selected project via stdio. Shell and cache are off."
	default:
		info.Detail = "Adds read and inspection tools for this project via stdio. Shell and cache are off."
	}
}

func (a *App) AgentProfile(root, id string) (string, error) {
	if root == "" {
		return companion.AutoProfile(id)
	}
	root, err := a.Project(root)
	if err != nil {
		return "", err
	}
	return companion.Profile(root, id, false)
}

// Serialize desktop requests and recheck registration after confirmation.
var enableMu sync.Mutex

// FolderSetup lists agents with a TokenSaver entry in one folder's own
// project settings. User-wide entries are reported by Agents("").
type FolderSetup struct {
	Path    string   `json:"path"`
	Name    string   `json:"name"`
	Missing bool     `json:"missing"`
	Agents  []string `json:"agents"`
}

// Bound the work done for Overview. The UI keeps six recent folders.
const maxFolderSetups = 8

// ProjectSetups inspects only the project settings files Desktop manages,
// for folders the user chose before. It never reads user-wide settings,
// creates files or starts a client. A moved or deleted folder is marked
// missing instead of failing the whole request.
func (a *App) ProjectSetups(paths []string) []FolderSetup {
	out := []FolderSetup{}
	seen := map[string]bool{}
	for _, path := range paths {
		if len(out) == maxFolderSetups {
			break
		}
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		setup := FolderSetup{Path: path, Name: filepath.Base(path), Agents: []string{}}
		root, err := a.Project(path)
		if err != nil {
			setup.Missing = true
			out = append(out, setup)
			continue
		}
		for _, id := range projectAgentOrder {
			info := AgentInfo{ID: id, Scope: "project", Path: filepath.Join(root, projectAgentFiles[id])}
			info.inspect(root)
			if info.Configured {
				setup.Agents = append(setup.Agents, id)
			}
		}
		out = append(out, setup)
	}
	return out
}

// projectAgentOrder fixes the iteration order of projectAgentFiles.
var projectAgentOrder = func() []string {
	ids := make([]string, 0, len(projectAgentFiles))
	for id := range projectAgentFiles {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}()

// Larger settings files are reported as unreadable instead of loaded.
const maxHookSettings = 4 << 20

// agentHookStatus inspects the PreToolUse hooks that tokensaver init manages.
// initWrites is false when the agent reads a file that init does not edit.
func agentHookStatus(agent, path string, initWrites bool) *HookInfo {
	hook := &HookInfo{Status: "none", Path: path}
	current, _ := companion.Path()
	if resolved, err := filepath.EvalSymlinks(current); err == nil {
		current = resolved
	}
	targets, err := userHookTargets(agent, path, current)
	switch {
	case err != nil:
		hook.Status = "unreadable"
		hook.Detail = "Check the hook settings file and its permissions. The MCP entry is reported separately."
		return hook
	case slices.Contains(targets, "missing"):
		hook.Status = "stale"
		hook.Detail = "TokenSaver could not find a runnable hook executable. Check the path in your settings."
	case slices.Contains(targets, "current"):
		hook.Status = "installed"
		hook.Detail = "Rewrites shell commands with this TokenSaver. The MCP entry is reported separately."
		return hook
	case len(targets) > 0:
		hook.Status = "other"
		hook.Detail = "This hook uses a separate TokenSaver executable. Check its version if activity is missing."
	default:
		hook.Detail = "Optional and separate from MCP."
	}
	if !initWrites {
		hook.Detail += " tokensaver init edits a different settings file, so update this one manually."
		return hook
	}
	if hook.Status == "stale" {
		hook.Repair = "tokensaver init --agent " + agent
	}
	return hook
}

// userHookTargets returns the state of each tokensaver hook executable for
// agent. A missing file has no hooks. Commands are not kept.
func userHookTargets(agent, path, current string) ([]string, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxHookSettings {
		return nil, errors.New("unsupported hook settings file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	invalid := errors.New("hook settings are not valid")
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil || settings == nil {
		return nil, invalid
	}
	families, ok := settings["hooks"].(map[string]any)
	if _, present := settings["hooks"]; present && !ok {
		return nil, invalid
	}
	entries, ok := families["PreToolUse"].([]any)
	if _, present := families["PreToolUse"]; present && !ok {
		return nil, invalid
	}
	var targets []string
	for _, e := range entries {
		entry, _ := e.(map[string]any)
		children, _ := entry["hooks"].([]any)
		for _, c := range children {
			child, _ := c.(map[string]any)
			command, _ := child["command"].(string)
			if child["type"] == "command" && hooks.IsHook(command, agent) {
				targets = append(targets, hookTargetState(hooks.HookExecutable(command), current))
			}
		}
	}
	return targets, nil
}

// hookTargetState checks the executable without running it: "missing",
// "current" for this binary or "other" for another runnable file.
func hookTargetState(exe, current string) string {
	if !filepath.IsAbs(exe) {
		// A relative path depends on the agent's working folder.
		if strings.ContainsAny(exe, `/\`) {
			return "missing"
		}
		found, err := exec.LookPath(exe)
		if err != nil {
			return "missing"
		}
		exe = found
	}
	info, err := os.Stat(exe)
	if err != nil || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
		return "missing"
	}
	if mine, err := os.Stat(current); err == nil && os.SameFile(info, mine) {
		return "current"
	}
	return "other"
}
