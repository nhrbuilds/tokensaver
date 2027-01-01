package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigReview(t *testing.T) {
	root := agentProject(t)
	app := new(App)
	preview, err := app.ReviewConfig(root, "vscode", "standard")
	if err != nil || !preview.Agent.CanEnable || preview.Agent.Existing || preview.Agent.Path != filepath.Join(root, ".vscode", "mcp.json") {
		t.Fatal(preview, err)
	}
	if _, err := os.Stat(filepath.Dir(preview.Agent.Path)); !os.IsNotExist(err) {
		t.Fatal("review created folder", err)
	}
	app.CancelConfig(preview.ID)
	if _, err := app.ConfirmConfig(preview.ID); !errors.Is(err, errReviewChanged) {
		t.Fatal(err)
	}
	preview, err = app.ReviewConfig(root, "vscode", "batch")
	if err != nil || !strings.Contains(preview.Profile, "--batch-only") {
		t.Fatal(preview, err)
	}
	path := preview.Agent.Path
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	original := `{"inputs":[],"servers":{"other":{"command":"existing"}}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ConfirmConfig(preview.ID); !errors.Is(err, errReviewChanged) {
		t.Fatal("did not detect change", err)
	}
	preview, err = app.ReviewConfig(root, "vscode", "batch")
	if err != nil || !preview.Agent.Existing {
		t.Fatal(preview, err)
	}
	if _, err := app.ConfirmConfig(preview.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.ConfirmConfig(preview.ID); !errors.Is(err, errReviewChanged) {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "--batch-only") || !strings.Contains(string(b), "existing") || !findAgent(t, root, "vscode").Configured {
		t.Fatal(string(b), err)
	}
}
func TestConfigExportAllAgents(t *testing.T) {
	root := agentProject(t)
	app := new(App)
	agents, err := app.Agents(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		t.Run(a.ID, func(t *testing.T) {
			preview, err := app.ReviewConfig(root, a.ID, "standard")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.SaveConfigFile("not-confirmed"); err == nil {
				t.Fatal("accepted wrong preview")
			}
			path, err := app.SaveConfigFile(preview.ID)
			if err != nil || path != preview.ExportPath {
				t.Fatal(path, err)
			}
			if _, err = app.SaveConfigFile(preview.ID); err == nil {
				t.Fatal("overwrote existing profile")
			}
			b, err := os.ReadFile(path)
			if err != nil || string(b) != preview.Profile {
				t.Fatal("unexpected export", err)
			}
			if a.Path != "" {
				if _, err := os.Stat(a.Path); !os.IsNotExist(err) {
					t.Fatal("export edited settings", err)
				}
			}
		})
	}
}
func TestAdditionalProjectSettings(t *testing.T) {
	for _, id := range []string{"cursor", "gemini", "vibe", "vscode", "devin"} {
		t.Run(id, func(t *testing.T) {
			root := agentProject(t)
			app := new(App)
			if _, err := app.EnableAgent(root, id); err != nil {
				t.Fatal(err)
			}
			info := findAgent(t, root, id)
			if info.Path != filepath.Join(root, projectAgentFiles[id]) || !info.Configured || info.CanEnable {
				t.Fatal(info)
			}
		})
	}
}
