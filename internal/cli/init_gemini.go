package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tokensaver/internal/hooks"
)

// geminiSettingsFile is Gemini CLI's user settings document.
func geminiSettingsFile() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gemini", "settings.json"), nil
}

// geminiInit installs the BeforeTool hook for run_shell_command into Gemini
// CLI's settings, merging with whatever the user already has. Gemini's hook
// contract is documented: tool_input merges into the model's arguments.
func geminiInit(uninstall, dryRun, yes bool) error {
	path, err := geminiSettingsFile()
	if err != nil {
		return err
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	settings, err := readSettings(path)
	if err != nil {
		return err
	}
	changed := false
	if uninstall {
		changed = geminiRemove(settings)
	} else {
		changed = geminiAdd(settings, exe)
	}
	if !changed {
		fmt.Println("nothing to do:", path)
		return nil
	}
	if dryRun {
		data, _ := json.MarshalIndent(settings, "", "  ")
		fmt.Printf("dry run for %s:\n%s\n", path, data)
		return nil
	}
	if !yes && stdinIsTerminal() {
		verb := "Install"
		if uninstall {
			verb = "Remove"
		}
		fmt.Printf("%s the tokensaver hook in %s? [y/N] ", verb, path)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := writeSettings(path, settings); err != nil {
		return err
	}
	fmt.Println("updated", path)
	if !uninstall {
		fmt.Println("Note: Gemini appends a \"[System] Tool input parameters were modified\" note to")
		fmt.Println("      each rewritten command's output; it costs a few tokens back.")
	}
	return nil
}

// geminiGroup is the hooks.BeforeTool array of a Gemini settings document.
func geminiGroup(settings map[string]any) []any {
	hooksMap, _ := settings["hooks"].(map[string]any)
	group, _ := hooksMap["BeforeTool"].([]any)
	return group
}

// geminiAdd merges the tokensaver entry; it is idempotent.
func geminiAdd(settings map[string]any, exe string) bool {
	for _, e := range geminiGroup(settings) {
		if entry, ok := e.(map[string]any); ok && geminiEntryIsOurs(entry) {
			return false
		}
	}
	hooksMap, _ := settings["hooks"].(map[string]any)
	if hooksMap == nil {
		hooksMap = map[string]any{}
		settings["hooks"] = hooksMap
	}
	hooksMap["BeforeTool"] = append(geminiGroup(settings), map[string]any{
		"matcher": "run_shell_command",
		"hooks": []any{map[string]any{
			"type":    "command",
			"name":    "tokensaver",
			"command": `"` + exe + `" hook gemini`,
		}},
	})
	return true
}

// geminiRemove drops only tokensaver's entries.
func geminiRemove(settings map[string]any) bool {
	return hooks.RemoveGroup(settings, "BeforeTool", geminiEntryIsOurs)
}

// geminiEntryIsOurs reports whether a BeforeTool entry launches tokensaver.
func geminiEntryIsOurs(entry map[string]any) bool {
	group, ok := entry["hooks"].([]any)
	if !ok {
		return false
	}
	for _, h := range group {
		if hook, ok := h.(map[string]any); ok {
			if command, ok := hook["command"].(string); ok && hooks.IsHook(command, "gemini") {
				return true
			}
		}
	}
	return false
}

// copilotHooksFile is the dedicated hooks document for GitHub Copilot:
// ~/.copilot/hooks/tokensaver.json for a user install (respecting
// COPILOT_HOME), .github/hooks/tokensaver.json for a project.
func copilotHooksFile(scope string) (string, error) {
	if scope == "project" {
		root, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return filepath.Join(root, ".github", "hooks", "tokensaver.json"), nil
	}
	dir := os.Getenv("COPILOT_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".copilot")
	}
	return filepath.Join(dir, "hooks", "tokensaver.json"), nil
}

// copilotInit installs the dedicated hooks file. A single PascalCase
// PreToolUse entry covers Copilot CLI and VS Code; a second camelCase entry
// would run the hook twice per tool call.
func copilotInit(scope string, uninstall, dryRun, yes bool) error {
	path, err := copilotHooksFile(scope)
	if err != nil {
		return err
	}
	exe, err := executablePath()
	if err != nil {
		return err
	}
	want := map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "Bash",
				"hooks": []any{map[string]any{
					"type":    "command",
					"command": `"` + exe + `" hook copilot`,
				}},
			}},
		},
	}
	existing, err := readSettings(path)
	if err != nil {
		return err
	}
	_, err = os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil && !jsonEqual(existing, want) && !copilotFileIsOurs(existing) {
		if uninstall {
			fmt.Println("not removed:", path, "(modified)")
			return nil
		}
		return fmt.Errorf("%s has custom hooks; refusing to overwrite", path)
	}
	if uninstall {
		if os.IsNotExist(err) {
			return nil
		}
		if dryRun {
			fmt.Println("dry run: would remove", path)
			return nil
		}
		if !yes && stdinIsTerminal() {
			fmt.Printf("Remove the hook in %s? [y/N] ", path)
			if !confirm() {
				return nil
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		fmt.Println("removed", path)
		return nil
	}
	if jsonEqual(existing, want) {
		fmt.Println("nothing to do:", path)
		return nil
	}
	if dryRun {
		data, _ := json.MarshalIndent(want, "", "  ")
		fmt.Printf("dry run for %s:\n%s\n", path, data)
		return nil
	}
	if !yes && stdinIsTerminal() {
		fmt.Printf("Install the tokensaver hook in %s? [y/N] ", path)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := writeSettings(path, want); err != nil {
		return err
	}
	fmt.Println("updated", path)
	fmt.Println("Note: Copilot's command-hook rewrite field is verified by documentation, not by a")
	fmt.Println("      live session yet; `tokensaver doctor` marks it experimental.")
	return nil
}

// copilotFileIsOurs reports whether an existing hooks file contains only a
// tokensaver entry, so a modified file is never silently replaced.
func copilotFileIsOurs(settings map[string]any) bool {
	families, _ := settings["hooks"].(map[string]any)
	groups, _ := families["PreToolUse"].([]any)
	if len(settings) != 1 || len(families) != 1 || len(groups) != 1 {
		return false
	}
	group, _ := groups[0].(map[string]any)
	children, _ := group["hooks"].([]any)
	if len(children) != 1 {
		return false
	}
	hook, _ := children[0].(map[string]any)
	cmd, _ := hook["command"].(string)
	return hooks.IsHook(cmd, "copilot") && strings.HasSuffix(cmd, " hook copilot") && jsonEqual(group, hooks.Entry(cmd))
}
