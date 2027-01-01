// Package hooks turns a hook payload into an updated command and edits the
// agent settings files that install tokensaver's hook. Hooks never approve a
// command for Claude Code and exit silently on every error path.
package hooks

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Output builds the hook reply for a rewritten command. Claude Code, Gemini,
// Copilot and Vibe receive no permission decision, so the agent's own flow
// still applies. Codex accepts updatedInput only together with
// permissionDecision "allow" (learn.chatgpt.com/docs/hooks), and Cursor
// documents permission as part of the reply without saying it may be omitted
// (cursor.com/docs/hooks). Callers must therefore rewrite only read-only
// commands for those two. Vibe reads a snake_case envelope, runs hooks before
// its permission prompt and treats a missing decision as "do not deny".
// Gemini merges tool_input into the arguments; Cursor and Copilot take a full
// replacement, so they receive every field the payload carried.
func Output(agent, command string, toolInput map[string]any) []byte {
	updated := map[string]any{}
	for k, v := range toolInput {
		updated[k] = v
	}
	updated["command"] = command
	var body map[string]any
	switch agent {
	case "codex":
		body = map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":      "PreToolUse",
				"permissionDecision": "allow",
				"updatedInput":       updated,
			},
		}
	case "vibe":
		body = map[string]any{
			"hook_specific_output": map[string]any{
				"tool_input": updated,
			},
		}
	case "gemini":
		// tool_input merges into the arguments; no decision is sent, so
		// the hook never approves.
		body = map[string]any{
			"hookSpecificOutput": map[string]any{
				"tool_input": updated,
			},
		}
	case "cursor":
		body = map[string]any{
			"permission":    "allow",
			"updated_input": updated,
		}
	case "copilot":
		// The PascalCase entry documents updatedInput; the camelCase
		// preToolUse documents modifiedArgs. Both are sent, so the runtime
		// picks the one it honors. No permission decision: Copilot applies
		// its own flow to the rewritten command, as Claude does.
		body = map[string]any{
			"updatedInput": updated,
			"modifiedArgs": updated,
		}
	default:
		body = map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName": "PreToolUse",
				"updatedInput":  updated,
			},
		}
	}
	return mustJSON(body)
}

// NoRewriteOutput is what an agent receives when the command stays as
// written. Most agents take silence; Gemini and Cursor require a JSON
// document on every path.
func NoRewriteOutput(agent string) []byte {
	switch agent {
	case "gemini", "cursor":
		return mustJSON(map[string]any{})
	}
	return nil
}

// ParsePayload decodes one agent's hook payload and returns the command and
// the tool's full argument object, which the reply echoes back. Copilot's
// camelCase form carries the arguments as a JSON-encoded string.
func ParsePayload(agent string, data []byte) (command string, toolInput map[string]any, ok bool) {
	var doc map[string]any
	if json.Unmarshal(data, &doc) != nil {
		return "", nil, false
	}
	if agent == "copilot" {
		if raw, isStr := doc["toolArgs"].(string); isStr {
			var inner map[string]any
			if json.Unmarshal([]byte(raw), &inner) != nil {
				return "", nil, false
			}
			if c, isStr := inner["command"].(string); isStr && c != "" {
				return c, inner, true
			}
			return "", nil, false
		}
	}
	input, _ := doc["tool_input"].(map[string]any)
	if input == nil {
		return "", nil, false
	}
	if c, isStr := input["command"].(string); isStr && c != "" {
		return c, input, true
	}
	return "", nil, false
}

// Dirs returns the workspace a payload names and the directory the command
// runs in. Either is empty when the payload does not say.
func Dirs(data []byte, toolInput map[string]any) (workspace, dir string) {
	var doc struct {
		Cwd   string   `json:"cwd"`
		Roots []string `json:"workspace_roots"`
	}
	// A payload that does not parse leaves both empty.
	_ = json.Unmarshal(data, &doc)
	workspace = doc.Cwd
	if len(doc.Roots) > 0 {
		workspace = doc.Roots[0]
	}
	for _, key := range []string{"working_directory", "workdir", "cwd"} {
		if d, ok := toolInput[key].(string); ok && d != "" {
			return workspace, d
		}
	}
	return workspace, doc.Cwd
}

// Excluded reports whether the user's TOKENSAVER_HOOK_EXCLUDE pattern matches
// the command. An invalid pattern excludes nothing.
func Excluded(pattern, command string) bool {
	if pattern == "" {
		return false
	}
	re, err := compile(pattern)
	if err != nil {
		return false
	}
	return re.MatchString(command)
}

// Off reports whether the user disabled hook rewriting.
func Off() bool {
	switch strings.ToLower(getenv("TOKENSAVER_HOOK")) {
	case "off", "false", "0":
		return true
	}
	return false
}

// Entry is the settings entry tokensaver installs under hooks.PreToolUse.
func Entry(command string) map[string]any {
	return map[string]any{
		"matcher": "Bash",
		"hooks":   []any{map[string]any{"type": "command", "command": command}},
	}
}

// IsOurs reports whether one hooks.PreToolUse entry launches tokensaver's
// hook. Detection tolerates a quoted path and any executable location, but
// never matches a different command that merely mentions tokensaver.
func IsOurs(entry map[string]any) bool {
	group, ok := entry["hooks"].([]any)
	if !ok {
		return false
	}
	for _, h := range group {
		hook, ok := h.(map[string]any)
		if !ok || hook["type"] != "command" {
			continue
		}
		command, ok := hook["command"].(string)
		if !ok {
			continue
		}
		if isTokensaverHook(command) {
			return true
		}
	}
	return false
}

func isTokensaverHook(command string) bool {
	return IsHook(command, "claude", "codex", "vibe", "gemini", "cursor", "copilot")
}

// HookExecutable returns the possibly quoted executable name.
func HookExecutable(command string) string {
	fields := splitHookFields(command)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

// IsHook reports whether one hook command line launches this tokensaver
// executable's hook subcommand for one of the named agents. Detection
// tolerates a quoted path — which may contain spaces, as on Windows — in
// either quote style, and never matches a different command that merely
// mentions tokensaver. A bare "tokensaver hook" counts as ours for any
// agent, matching how the JSON installer detects its own entries.
func IsHook(command string, agents ...string) bool {
	fields := splitHookFields(command)
	if len(fields) < 2 {
		return false
	}
	exe := path.Base(strings.ReplaceAll(fields[0], "\\", "/"))
	if exe != "tokensaver" && exe != "tokensaver.exe" {
		return false
	}
	if fields[1] != "hook" {
		return false
	}
	if len(fields) == 2 {
		return true
	}
	// A compound command may contain unrelated user work.
	for _, arg := range fields[3:] {
		if strings.ContainsAny(arg, "|;&<>") {
			return false
		}
	}
	for _, a := range agents {
		if fields[2] == a {
			return true
		}
	}
	return false
}

// splitHookFields splits the hook command into the executable and its
// arguments, keeping a quoted executable path — which may contain spaces, as
// on Windows — in one field. The path is written double-quoted by init, and
// both quoting styles are tolerated on either platform.
func splitHookFields(command string) []string {
	command = strings.TrimSpace(command)
	for _, q := range []byte{'"', '\''} {
		if len(command) > 1 && command[0] == q {
			if i := strings.IndexByte(command[1:], q); i >= 0 {
				rest := strings.TrimSpace(command[i+2:])
				return append([]string{command[1 : i+1]}, strings.Fields(rest)...)
			}
			return nil
		}
	}
	return strings.Fields(command)
}

// Install merges tokensaver's entry into the settings document and reports
// whether anything changed. Foreign entries are never touched. When the only
// installed hooks point at an absolute executable that no longer exists, a
// hook written exactly as command would be for the same agent is repointed
// at command. Sibling hooks, extra fields and customized commands stay as
// they are.
func Install(settings map[string]any, command string) bool {
	ours := false
	var stale []map[string]any
	for _, e := range hookGroup(settings) {
		entry, ok := e.(map[string]any)
		if !ok || !IsOurs(entry) {
			continue
		}
		ours = true
		children, _ := entry["hooks"].([]any)
		for _, c := range children {
			hook, ok := c.(map[string]any)
			if !ok || hook["type"] != "command" {
				continue
			}
			old, _ := hook["command"].(string)
			if !isTokensaverHook(old) {
				continue
			}
			if !missingExecutable(old) {
				// A working hook is already installed.
				return false
			}
			if sameGeneratedHook(old, command) {
				stale = append(stale, hook)
			}
		}
	}
	if ours {
		for _, hook := range stale {
			hook["command"] = command
		}
		return len(stale) > 0
	}
	hooks, _ := settings["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		settings["hooks"] = hooks
	}
	pre, _ := hooks["PreToolUse"].([]any)
	hooks["PreToolUse"] = append(pre, Entry(command))
	return true
}

// missingExecutable reports whether a hook command names an absolute
// executable path that does not exist. A bare or relative name resolves at
// run time, so it is never called missing.
func missingExecutable(command string) bool {
	exe := HookExecutable(command)
	if !filepath.IsAbs(exe) && !path.IsAbs(strings.ReplaceAll(exe, "\\", "/")) {
		return false
	}
	_, err := os.Stat(exe)
	return errors.Is(err, os.ErrNotExist)
}

// sameGeneratedHook reports whether old is the plain "<exe> hook <agent>"
// form and command is the same form for the same agent with another
// executable.
func sameGeneratedHook(old, command string) bool {
	was, now := splitHookFields(old), splitHookFields(command)
	return len(was) == 3 && len(now) == 3 && was[0] != now[0] &&
		was[1] == "hook" && now[1] == "hook" && now[2] == was[2] && filepath.IsAbs(now[0]) &&
		old == `"`+was[0]+`" hook `+was[2]
}

// Uninstall removes only tokensaver's entries and reports whether the
// document changed.
func Uninstall(settings map[string]any) bool {
	return RemoveGroup(settings, "PreToolUse", IsOurs)
}

// RemoveGroup preserves other commands sharing a matcher with tokensaver.
func RemoveGroup(settings map[string]any, event string, ours func(map[string]any) bool) bool {
	families, _ := settings["hooks"].(map[string]any)
	group, _ := families[event].([]any)
	kept := group[:0]
	changed := false
	for _, e := range group {
		entry, _ := e.(map[string]any)
		children, _ := entry["hooks"].([]any)
		remaining := children[:0]
		for _, child := range children {
			if ours(map[string]any{"hooks": []any{child}}) {
				changed = true
				continue
			}
			remaining = append(remaining, child)
		}
		if len(remaining) != len(children) {
			if len(remaining) == 0 {
				continue
			}
			entry["hooks"] = remaining
		}
		kept = append(kept, e)
	}
	if !changed {
		return false
	}
	if len(kept) == 0 {
		delete(families, event)
	} else {
		families[event] = kept
	}
	if len(families) == 0 {
		delete(settings, "hooks")
	}
	return true
}

func hookGroup(settings map[string]any) []any {
	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		return nil
	}
	pre, _ := hooks["PreToolUse"].([]any)
	return pre
}
