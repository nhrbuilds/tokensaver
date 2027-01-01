package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// Keep file contents, scope and destination on the Go side. The webview
// confirms a single preview and cannot supply replacement configuration bytes.
type ConfigPreview struct {
	ID         string    `json:"id"`
	Agent      AgentInfo `json:"agent"`
	Profile    string    `json:"profile"`
	ExportPath string    `json:"exportPath"`
}

type configReview struct {
	ConfigPreview
	root string
	mode string
}

var errReviewChanged = errors.New("settings changed since review. Close setup and review the latest settings")

func (a *App) ReviewConfig(root, id, mode string) (ConfigPreview, error) {
	enableMu.Lock()
	defer enableMu.Unlock()
	a.pending = nil
	var preview ConfigPreview
	if root != "" {
		var err error
		root, err = a.Project(root)
		if err != nil {
			return preview, err
		}
	}
	list, err := a.Agents(root)
	if err != nil {
		return preview, err
	}
	for _, item := range list {
		if item.ID == id {
			preview.Agent = item
			break
		}
	}
	if preview.Agent.ID == "" {
		return preview, errors.New("unknown agent")
	}
	switch mode {
	case "standard":
		preview.Profile, err = a.AgentProfile(root, id)
	case "batch":
		if root == "" {
			return preview, errors.New("select a project first")
		}
		preview.Profile, err = a.Profile(root, id, true)
	default:
		return preview, errors.New("unknown setup mode")
	}
	if err != nil {
		return ConfigPreview{}, err
	}
	ext := ".json"
	if id == "codex" || id == "vibe" {
		ext = ".toml"
	}
	home, err := os.UserConfigDir()
	if err != nil {
		return ConfigPreview{}, err
	}
	scope := mode
	if mode == "standard" {
		scope = "project"
		if root == "" {
			scope = "workspaces"
		}
	}
	preview.ExportPath = filepath.Join(home, "tokensaver", "profiles", "tokensaver-"+id+"-"+scope+ext)
	preview.ID = rand.Text()
	a.pending = &configReview{preview, root, mode}
	return preview, nil
}

func (a *App) CancelConfig(id string) {
	enableMu.Lock()
	defer enableMu.Unlock()
	if a.pending != nil && a.pending.ID == id {
		a.pending = nil
	}
}

func (a *App) ConfirmConfig(id string) (string, error) {
	enableMu.Lock()
	defer enableMu.Unlock()
	review := a.pending
	if review == nil || review.ID != id {
		return "", errReviewChanged
	}
	a.pending = nil
	info := review.Agent
	if !info.CanEnable {
		return "", errors.New(info.Detail)
	}
	list, err := a.Agents(review.root)
	if err != nil {
		return "", err
	}
	for _, current := range list {
		if current.ID != info.ID {
			continue
		}
		if !current.CanEnable || current.Path != info.Path || current.Scope != info.Scope || current.Existing != info.Existing || current.revision != info.revision || current.Installer != info.Installer {
			return "", errReviewChanged
		}
		if info.Installer != "" {
			if info.ID != "claude" || review.root != "" {
				return "", errReviewChanged
			}
			return addClaudeUser(info, review.Profile)
		}
		backup, err := installAgent(review.root, info, []byte(review.Profile))
		if err != nil {
			return "", err
		}
		message := "Saved " + info.Path
		if backup != "" {
			message += ". Backup saved to " + backup
		}
		return message, nil
	}
	return "", errReviewChanged
}

// Exporting is distinct from installing. Never overwrite an existing file.
func (a *App) SaveConfigFile(id string) (string, error) {
	enableMu.Lock()
	defer enableMu.Unlock()
	if a.pending == nil || a.pending.ID != id {
		return "", errReviewChanged
	}
	target := a.pending.ExportPath
	parent := filepath.Dir(target)
	if !filepath.IsAbs(target) || checkAgentDirectory(parent) != nil {
		return "", errAgentConfig
	}
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	name := filepath.Base(target)
	tmp := ".tokensaver-" + rand.Text()
	file, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer dir.Remove(tmp)
	_, err = file.WriteString(a.pending.Profile)
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if err = dir.Link(tmp, name); errors.Is(err, os.ErrExist) {
		return "", errors.New("a file already exists here. Choose another folder or rename the existing file")
	} else if err != nil {
		return "", err
	}
	return target, nil
}

// Resolve installed Claude Code outside the project. Never run a workspace
// script from PATH or write directly into Claude's live account state.
func claudeInstaller(home string) string {
	paths := []string{filepath.Join(home, ".local", "bin", "claude")}
	if runtime.GOOS == "windows" {
		paths = []string{paths[0] + ".exe"}
	} else {
		paths = append(paths, "/usr/local/bin/claude", "/opt/homebrew/bin/claude", "/usr/bin/claude")
	}
	for _, path := range paths {
		if filepath.IsAbs(path) {
			if p, err := exec.LookPath(path); err == nil {
				return p
			}
		}
	}
	return ""
}

func addClaudeUser(info AgentInfo, profile string) (string, error) {
	var cfg struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal([]byte(profile), &cfg) != nil || len(cfg.Servers["tokensaver"]) == 0 {
		return "", errAgentConfig
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, info.Installer, "mcp", "add-json", "--scope", "user", "tokensaver", string(cfg.Servers["tokensaver"]))
	cmd.Dir = home
	prepareLaunch(cmd)
	if cmd.Run() != nil {
		return "", errors.New("Claude Code could not add TokenSaver. Check /mcp for an existing entry or use One project")
	}
	return fmt.Sprintf("Claude Code saved TokenSaver in your user settings (%s).", info.Path), nil
}

// The system picker only selects a folder. TokenSaver displays the complete
// destination in its own dialog before a separate confirmation can write it.
func (a *App) ChooseConfigFolder(id string) (string, error) {
	folder, err := wailsruntime.OpenDirectoryDialog(a.ctx, wailsruntime.OpenDialogOptions{Title: "Choose where to save the profile"})
	if err != nil || folder == "" {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	enableMu.Lock()
	defer enableMu.Unlock()
	if a.pending == nil || a.pending.ID != id {
		return "", errReviewChanged
	}
	a.pending.ExportPath = filepath.Join(resolved, filepath.Base(a.pending.ExportPath))
	return a.pending.ExportPath, nil
}
