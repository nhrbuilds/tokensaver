package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"tokensaver/internal/hooks"
)

// Vibe stores hooks in hooks.toml files of [[hooks]] tables, not in a JSON
// settings document. Merging is done on the text so a user's comments, key
// order and foreign entries survive untouched; go-toml validates the result.

// vibeHooksFile resolves the hooks.toml for one scope. User scope is
// ~/.vibe/hooks.toml; project scope is .vibe/hooks.toml in the working
// directory, which Vibe reads only from trusted folders.
func vibeHooksFile(scope string) (string, error) {
	if scope == "project" {
		root, err := os.Getwd()
		if err != nil {
			return "", err
		}
		return filepath.Join(root, ".vibe", "hooks.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".vibe", "hooks.toml"), nil
}

// vibeEntryBlock is the [[hooks]] table tokensaver installs. The matcher is
// Vibe's documented shell-tool form; background commands go through
// process_start. The command is written as a TOML literal string so Windows
// paths keep their backslashes. There is no leading blank line: uninstall
// then restores the previous file byte for byte.
func vibeEntryBlock(exe string) string {
	return "[[hooks]]\n" +
		"name = \"tokensaver\"\n" +
		"type = \"pre_tool\"\n" +
		"match = \"re:bash|process_start\"\n" +
		"command = '\"" + exe + "\" hook vibe'\n" +
		"description = \"Condense verbose shell command output locally\"\n"
}

// isVibeHookCommand reports whether one hooks.toml command line launches
// tokensaver's vibe hook, tolerating a quoted path — with spaces, as on
// Windows — in either quote style.
func isVibeHookCommand(command string) bool {
	return hooks.IsHook(command, "vibe")
}

// parseVibeHooks validates the file and returns the hooks array. A missing
// file parses as no hooks.
func parseVibeHooks(data []byte, path string) ([]map[string]any, error) {
	var doc struct {
		Hooks []map[string]any `toml:"hooks"`
	}
	if len(data) == 0 {
		return nil, nil
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s is not valid TOML: %w", path, err)
	}
	return doc.Hooks, nil
}

// hasVibeEntry reports whether the parsed hooks contain tokensaver's entry.
func hasVibeEntry(entries []map[string]any) bool {
	for _, e := range entries {
		if c, ok := e["command"].(string); ok && isVibeHookCommand(c) {
			return true
		}
	}
	return false
}

// installVibeHooks appends tokensaver's [[hooks]] table to data and returns
// the new content. Existing bytes are never reordered or reformatted.
func installVibeHooks(data []byte, exe string) []byte {
	text := string(data)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return []byte(text + vibeEntryBlock(exe))
}

// uninstallVibeHooks removes every [[hooks]] table whose command launches
// tokensaver's vibe hook, leaving all other bytes as they are. It reports
// whether anything changed.
func uninstallVibeHooks(data []byte) ([]byte, bool) {
	lines := strings.SplitAfter(string(data), "\n")
	out := make([]string, 0, len(lines))
	changed := false
	for i := 0; i < len(lines); {
		if strings.TrimSpace(lines[i]) != "[[hooks]]" {
			out = append(out, lines[i])
			i++
			continue
		}
		// Collect the whole table: from the header to the next top-level
		// table or array-of-tables header, or the end of the file.
		j := i + 1
		for j < len(lines) && !isTopLevelHeader(lines[j]) {
			j++
		}
		block := strings.Join(lines[i:j], "")
		if blockContainsVibeHook(block) {
			changed = true
		} else {
			out = append(out, lines[i:j]...)
		}
		i = j
	}
	if !changed {
		return data, false
	}
	return []byte(strings.Join(out, "")), true
}

// isTopLevelHeader reports whether a line opens a new table or
// array-of-tables at the top level, ending the previous table.
func isTopLevelHeader(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return false
	}
	return strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")
}

// blockContainsVibeHook reports whether one [[hooks]] table's command line
// launches tokensaver's vibe hook.
func blockContainsVibeHook(block string) bool {
	for _, line := range strings.Split(block, "\n") {
		trimmed := strings.TrimSpace(line)
		value, ok := strings.CutPrefix(trimmed, "command")
		if !ok {
			continue
		}
		value = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(value), "="))
		if isVibeHookCommand(tomlValue(value)) {
			return true
		}
	}
	return false
}

// tomlValue strips one layer of TOML string quoting so the shell command
// inside can be parsed. It matches the first and last quote characters,
// which is exact for our literal-string entries and close enough for a
// hand-written basic string without embedded quotes.
func tomlValue(s string) string {
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') {
		if i := strings.LastIndexByte(s[1:], s[0]); i >= 0 {
			return s[1 : 1+i]
		}
		return s[1:]
	}
	return s
}

// vibeInit installs or removes tokensaver's hook in a Vibe hooks.toml file.
// The executable path comes from the caller so tests can name it.
func vibeInit(scope, exe string, uninstall, dryRun, yes bool) error {
	hooksPath, err := vibeHooksFile(scope)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(hooksPath)
	if errors.Is(err, os.ErrNotExist) {
		data = nil
	} else if err != nil {
		return err
	}
	entries, err := parseVibeHooks(data, hooksPath)
	if err != nil {
		return err
	}
	var changed bool
	var result []byte
	if uninstall {
		result, changed = uninstallVibeHooks(data)
	} else if hasVibeEntry(entries) {
		changed = false
		result = data
	} else {
		result = installVibeHooks(data, exe)
		changed = true
	}
	if !changed {
		fmt.Println("nothing to do:", hooksPath)
		return nil
	}
	if _, err := parseVibeHooks(result, hooksPath); err != nil {
		return fmt.Errorf("edit would break %s: %w", hooksPath, err)
	}
	if dryRun {
		fmt.Printf("dry run for %s:\n%s\n", hooksPath, result)
		return nil
	}
	if !yes && stdinIsTerminal() {
		verb := "Install"
		if uninstall {
			verb = "Remove"
		}
		fmt.Printf("%s the tokensaver hook in %s? [y/N] ", verb, hooksPath)
		if !confirm() {
			fmt.Println("cancelled")
			return nil
		}
	}
	if err := writeFileAtomic(hooksPath, result); err != nil {
		return err
	}
	if !uninstall {
		warnBareCommand()
		fmt.Println("Note: Vibe reads hooks.toml in new sessions; open a new session to activate it.")
		fmt.Println("Note: project scope (.vibe/hooks.toml) applies only in trusted folders.")
	}
	fmt.Println("updated", hooksPath)
	return nil
}
