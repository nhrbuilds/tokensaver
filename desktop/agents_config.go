package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

var (
	errAgentConfig         = errors.New("review this MCP configuration manually before editing it")
	errAgentReadOnly       = errors.New("the settings file is read-only; make it writable or merge the profile manually")
	errAgentFolderReadOnly = errors.New("the settings folder is read-only; check its permissions or merge the profile manually")
	errAgentParentBlocked  = errors.New("the parent folder is read-only; check its permissions before installing")
)

// Never send parser diagnostics or arbitrary settings (which can include API
// keys) to the webview. A nil profile performs the same check without editing.
func mergeAgentConfig(id string, data, profile []byte) ([]byte, bool, error) {
	if id == "codex" || id == "vibe" {
		found, err := hasAgentTOML(id, data)
		if err != nil || found || profile == nil {
			return nil, found, err
		}
		out := append(append(data, '\n'), profile...)
		if added, err := hasAgentTOML(id, out); err != nil || !added {
			return nil, false, errAgentConfig
		}
		return out, false, nil
	}

	path := []string{"mcpServers", "tokensaver"}
	switch id {
	case "vscode":
		path[0] = "servers"
	case "zed":
		path[0] = "context_servers"
	case "opencode":
		path = []string{"mcp", "servers", "tokensaver"}
	}
	var snippet map[string]json.RawMessage
	if profile != nil && (json.Unmarshal(profile, &snippet) != nil || snippet[path[0]] == nil) {
		return nil, false, errAgentConfig
	}
	if data == nil {
		data = []byte("{}")
	}
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, false, errAgentConfig
	}
	return insertAgentJSON(data, path, snippet[path[0]], id == "opencode")
}

func hasAgentTOML(id string, data []byte) (bool, error) {
	if id == "vibe" {
		var doc struct {
			Servers []struct {
				Name string `toml:"name"`
			} `toml:"mcp_servers"`
		}
		if toml.Unmarshal(data, &doc) != nil {
			return false, errAgentConfig
		}
		for _, server := range doc.Servers {
			if server.Name == "" {
				return false, errAgentConfig
			}
			if server.Name == "tokensaver" {
				return true, nil
			}
		}
		return false, nil
	}
	var doc struct {
		Servers map[string]any `toml:"mcp_servers"`
	}
	if toml.Unmarshal(data, &doc) != nil {
		return false, errAgentConfig
	}
	_, found := doc.Servers["tokensaver"]
	return found, nil
}

// Insert only the missing member. Keeping unrelated bytes intact avoids
// rounding large numbers or rewriting unrelated settings and credentials.
func insertAgentJSON(data []byte, path []string, value json.RawMessage, opencode bool) ([]byte, bool, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if start, _ := dec.Token(); start != json.Delim('{') {
		return nil, false, errAgentConfig
	}
	seen := map[string]bool{}
	var position int64
	var child json.RawMessage
	for dec.More() {
		token, err := dec.Token()
		key, ok := token.(string)
		if err != nil || !ok || seen[key] {
			return nil, false, errAgentConfig
		}
		seen[key] = true
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, false, errAgentConfig
		}
		if key == path[0] {
			child, position = raw, dec.InputOffset()
		}
	}
	// OpenCode also accepts a flat legacy map. Keep its existing layout.
	if opencode && path[0] == "servers" && len(seen) > 0 {
		if seen["tokensaver"] && seen["servers"] {
			return nil, false, errAgentConfig
		}
		if !seen["servers"] {
			path = path[1:]
			if seen["tokensaver"] {
				return nil, true, nil
			}
			if value != nil {
				var servers map[string]json.RawMessage
				if json.Unmarshal(value, &servers) != nil || servers["tokensaver"] == nil {
					return nil, false, errAgentConfig
				}
				value = servers["tokensaver"]
			}
		}
	}
	if child != nil {
		if len(path) == 1 {
			return nil, true, nil
		}
		var next map[string]json.RawMessage
		if value != nil && json.Unmarshal(value, &next) != nil {
			return nil, false, errAgentConfig
		}
		merged, found, err := insertAgentJSON(child, path[1:], next[path[1]], opencode)
		if err != nil || found || value == nil {
			return nil, found, err
		}
		start := position - int64(len(child))
		out := append(data[:start:start], merged...)
		return append(out, data[position:]...), false, nil
	}
	if value == nil {
		return nil, false, nil
	}
	end := bytes.LastIndexByte(data, '}')
	var out bytes.Buffer
	out.Write(data[:end])
	if len(seen) > 0 {
		out.WriteByte(',')
	}
	out.WriteString("\n  \"" + path[0] + "\": ")
	out.Write(value)
	out.WriteByte('\n')
	out.Write(data[end:])
	return out.Bytes(), false, nil
}

const maxAgentConfig = 2 << 20

// Tests can pause installation before the final unchanged check to exercise
// concurrent settings edits. It is nil in the application.
var agentBeforeCommit func()

// Reject redirected settings directories, including intermediate directories
// such as .cline/data. Stop at the user's home or an OS volume root.
func checkAgentDirectory(path string) error {
	home, _ := os.UserHomeDir()
	for path != home && filepath.Dir(path) != path {
		stat, err := os.Lstat(path)
		if !errors.Is(err, os.ErrNotExist) && (err != nil || !stat.IsDir()) {
			return errAgentConfig
		}
		path = filepath.Dir(path)
	}
	return nil
}

// Project settings that nest below the project directory. Only these
// supported targets may create missing folders during installation.
func agentCreatesSettingsDirectory(info AgentInfo) bool {
	if info.Scope == "user" {
		return true
	}
	if info.Scope != "project" {
		return false
	}
	switch info.ID {
	case "codex", "kiro", "qwen-code", "gemini", "devin", "cursor", "vibe", "vscode":
		return true
	}
	return false
}

// checkAgentWritable verifies the nearest existing directory may create or
// replace entries. Reading mode bits keeps discovery free of side effects.
func checkAgentWritable(path string) error {
	target := filepath.Clean(path)
	for {
		stat, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			next := filepath.Dir(path)
			if next == path {
				return errors.New("choose an existing parent folder for the settings directory")
			}
			path = next
			continue
		}
		if err != nil {
			return err
		}
		if !stat.IsDir() {
			return errors.New("choose a regular settings directory")
		}
		if stat.Mode().Perm()&0300 != 0300 {
			if filepath.Clean(path) == target {
				return errAgentFolderReadOnly
			}
			return errAgentParentBlocked
		}
		return nil
	}
}

// Create missing settings folders only for supported targets, and recheck
// the resulting path so a redirected directory cannot escape the project.
func installAgentDirectory(parent string, create bool) error {
	if err := checkAgentDirectory(parent); err != nil {
		return err
	}
	if err := checkAgentWritable(parent); err != nil {
		return err
	}
	if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) {
		if !create {
			return errors.New("choose a regular settings directory")
		}
		if err := os.MkdirAll(parent, 0700); err != nil {
			return fmt.Errorf("could not create the settings folder: %w", err)
		}
	} else if err != nil {
		return err
	}
	if err := checkAgentDirectory(parent); err != nil {
		return err
	}
	stat, err := os.Lstat(parent)
	if err != nil || !stat.IsDir() {
		return errors.New("choose a regular settings directory")
	}
	return nil
}

// agentInstallProblem reports why enabling would fail before the user
// confirms, so the UI can offer manual setup instead of a broken action.
func agentInstallProblem(info AgentInfo, fileExists bool) error {
	if fileExists {
		stat, err := os.Lstat(info.Path)
		if errors.Is(err, os.ErrNotExist) {
			return errors.New("agent settings changed, refresh and retry")
		}
		if err != nil || !stat.Mode().IsRegular() {
			return errAgentConfig
		}
		if stat.Mode().Perm()&0200 == 0 {
			return errAgentReadOnly
		}
	}
	parent := filepath.Dir(info.Path)
	if err := checkAgentDirectory(parent); err != nil {
		return err
	}
	if _, err := os.Lstat(parent); errors.Is(err, os.ErrNotExist) && !agentCreatesSettingsDirectory(info) {
		return errors.New("the settings folder is missing; restore it and retry")
	}
	return checkAgentWritable(parent)
}

func readAgentFile(path string) ([]byte, error) {
	// In particular a checkout may contain a .codex symlink pointing
	// outside the chosen folder. Do not inspect or modify its target.
	if err := checkAgentDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	dir, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return readAgentSettings(dir, filepath.Base(path))
}

func readAgentSettings(dir *os.Root, name string) ([]byte, error) {
	info, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxAgentConfig {
		return nil, errAgentConfig
	}
	file, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxAgentConfig+1))
	if err != nil || len(data) > maxAgentConfig {
		return nil, errAgentConfig
	}
	return data, nil
}

func installAgent(root string, info AgentInfo, profile []byte) (string, error) {
	if !filepath.IsAbs(info.Path) {
		return "", errors.New("choose an absolute settings path")
	}
	parent, name := filepath.Split(info.Path)
	parent = filepath.Clean(parent)
	if info.Scope == "project" {
		relative, ok := projectAgentFiles[info.ID]
		if !ok || root == "" || !filepath.IsAbs(root) || filepath.Clean(info.Path) != filepath.Join(root, relative) {
			return "", errors.New("project settings must stay inside the selected project")
		}
	}
	if err := installAgentDirectory(parent, agentCreatesSettingsDirectory(info)); err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	old, err := readAgentSettings(dir, name)
	if err != nil {
		return "", err
	}
	if info.Existing != (old != nil) || (old != nil && sha256.Sum256(old) != info.revision) {
		return "", errors.New("settings changed after review, reopen setup")
	}
	if old != nil {
		stat, err := dir.Lstat(name)
		if err != nil || !stat.Mode().IsRegular() {
			return "", errAgentConfig
		}
		if stat.Mode().Perm()&0200 == 0 {
			return "", errAgentReadOnly
		}
	}
	data, found, err := mergeAgentConfig(info.ID, old, profile)
	if err != nil || found || len(data) > maxAgentConfig || len(data) == 0 {
		return "", errAgentConfig
	}

	var backup string
	if old != nil {
		config, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		folder := filepath.Join(config, "tokensaver", "backups")
		if err := checkAgentDirectory(folder); err != nil {
			return "", err
		}
		if err := os.MkdirAll(folder, 0700); err != nil {
			return "", err
		}
		file, err := os.CreateTemp(folder, name+"-*.bak")
		if err != nil {
			return "", err
		}
		backup = file.Name()
		_, err = file.Write(old)
		if err := errors.Join(err, file.Close()); err != nil {
			return "", err
		}
	}

	tmp := ".tokensaver-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer dir.Remove(tmp)
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	if hook := agentBeforeCommit; hook != nil {
		hook()
	}
	current, err := readAgentSettings(dir, name)
	if err != nil || (old == nil) != (current == nil) || !bytes.Equal(old, current) {
		return "", errors.New("agent settings changed during setup, refresh and retry")
	}
	if old == nil {
		return backup, dir.Link(tmp, name)
	}
	return backup, dir.Rename(tmp, name)
}
