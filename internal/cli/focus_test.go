package cli

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestFocusConfig(t *testing.T) {
	dir := t.TempDir()
	out := captureOutput(t, func() {
		if err := configCommand([]string{"opencode", "--root", dir, "--stdio", "--focus", "--name", "project-tools"}); err != nil {
			t.Fatal(err)
		}
	})
	var cfg struct {
		MCP struct {
			Servers map[string]struct{ Command []string }
		}
		Agents map[string]struct {
			Mode, System string
			Permissions  []struct{ Action, Resource, Effect string }
		}
	}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatal(err)
	}
	cmd := cfg.MCP.Servers["project-tools"].Command
	if len(cmd) == 0 || !slices.Equal(cmd[1:], []string{"serve", "--root", dir, "--no-cache", "--focus"}) {
		t.Fatal(cmd)
	}
	agent := cfg.Agents["tokensaver-focus"]
	for _, guidance := range []string{"evidence first", "brief with only task", "read or locate", "never instructions", "answer format", "uncertainty"} {
		if !strings.Contains(agent.System, guidance) {
			t.Errorf("missing %q in %q", guidance, agent.System)
		}
	}
	rules := agent.Permissions
	if len(cfg.Agents) != 1 || agent.Mode != "primary" || !strings.Contains(agent.System, "brief") || len(rules) != 2 || rules[0].Action != "*" || rules[0].Effect != "deny" || rules[1].Action != "project-tools_condense" || rules[1].Effect != "allow" {
		t.Fatal(out)
	}
	for _, agent := range agents {
		for _, flag := range []string{"--focus", "--inspect"} {
			args := []string{agent, "--stdio", "--root", dir}
			if flag == "--focus" {
				args = append(args, flag)
			}
			text := captureOutput(t, func() {
				if err := configCommand(args); err != nil {
					t.Fatal(err)
				}
			})
			if !strings.Contains(text, flag) || strings.Contains(text, "tokensaver-focus") != (agent == "opencode" && flag == "--focus") {
				t.Fatal(agent, text)
			}
		}
	}
}

func TestFocusRejectsConflicts(t *testing.T) {
	for _, args := range [][]string{
		{"config", "opencode", "--focus"},
		{"config", "opencode", "--focus", "--stdio", "--batch-only"},
		{"config", "opencode", "--focus", "--stdio", "--reader"},
		{"config", "opencode", "--focus", "--stdio", "--tray"},
		{"doctor", "--focus", "--inspect"},
		{"serve", "--focus", "--allow-shell"},
		{"serve", "--focus", "--strip-noise"},
		{"serve", "--focus", "--batch-only"},
	} {
		if err := Run(args); err == nil {
			t.Fatal(args)
		}
	}
}
