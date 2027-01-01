package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

// TrayAgent is one identified agent application with its live connections.
type TrayAgent struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	MCP   int    `json:"mcp"`
	Proxy int    `json:"proxy"`
	Since string `json:"since"`
	Calls int64  `json:"calls"`
	Saved int64  `json:"saved"`
	Known bool   `json:"compared"`
}

// TrayDetails summarizes the shared server and local connections. Counts
// never include the same connection twice.
//
// Shared counts MCP sessions served by the shared server. Direct counts MCP
// sessions of TokenSaver processes an agent started itself. Proxy counts
// proxy connections. Unidentified counts connections whose client reported
// no recognized name. When Legacy is set, the running shared server predates
// agent reports, so its Shared sessions are unnamed and not in Unidentified.
type TrayDetails struct {
	State        string      `json:"state"`
	Address      string      `json:"address"`
	ReadOnly     bool        `json:"read_only"`
	Legacy       bool        `json:"legacy"`
	Shared       int         `json:"shared"`
	Direct       int         `json:"direct"`
	Proxy        int         `json:"proxy"`
	Unidentified int         `json:"unidentified"`
	Lifetime     string      `json:"lifetime"`
	Agents       []TrayAgent `json:"agents"`
}

// Replaced in tests.
var (
	trayAgents  = tray.Agents
	trayStatus  = tray.Status
	localCounts = func(now time.Time) presence.Counts {
		c := presence.New()
		c.IncludeLocal(now)
		return c
	}
	todayByAgent = func(now time.Time) map[string]analytics.Totals {
		dir, err := analytics.Directory()
		if err != nil {
			return nil
		}
		return today.read(dir, now)
	}
)

// todayCache rereads today's analytics only after the file changes, so a
// five-second refresh does not rescan the same records.
type todayCache struct {
	mu   sync.Mutex
	key  string
	rows map[string]analytics.Totals
}

var today todayCache

func (c *todayCache) read(dir string, now time.Time) map[string]analytics.Totals {
	date := now.Format(time.DateOnly)
	key := date
	if info, err := os.Stat(filepath.Join(dir, date+".jsonl")); err == nil {
		key = fmt.Sprint(date, info.Size(), info.ModTime().UnixNano())
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows != nil && c.key == key {
		return c.rows
	}
	data, err := overviewForAgent(dir, "global", "24h", "", now)
	if err != nil {
		return nil
	}
	out := make(map[string]analytics.Totals, len(data.Agents))
	for _, row := range data.Agents {
		out[row.Label] = row.Totals
	}
	c.key, c.rows = key, out
	return out
}

// Icons shipped in ui/brands, keyed by presence.Label output.
var agentIcons = map[string]string{
	"Claude Code": "claude", "Claude Desktop": "claude-desktop", "Codex": "codex",
	"OpenCode": "opencode", "Kiro": "kiro", "MiniMax Code": "minimax-code", "Cursor": "cursor", "VS Code": "vscode",
	"Cline": "cline", "Copilot": "copilot", "Gemini CLI": "gemini", "Qwen Code": "qwen-code",
	"JetBrains": "jetbrains", "Zed": "zed", "Windsurf": "windsurf", "Antigravity": "antigravity",
	"Devin": "devin", "Vibe": "vibe", "ZCode": "zcode",
}

func canonical(label string) bool { return label != "" && presence.Label(label) == label }

// fromLocal fills counts from records published by other TokenSaver
// processes. Use it only when the shared server did not already merge them.
func (d *TrayDetails) fromLocal(c presence.Counts) []tray.AgentInfo {
	byLabel := map[string]*tray.AgentInfo{}
	add := func(label string, n int, proxy bool) {
		if n <= 0 {
			return
		}
		if proxy {
			d.Proxy += n
		} else {
			d.Direct += n
		}
		if !canonical(label) {
			d.Unidentified += n
			return
		}
		a := byLabel[label]
		if a == nil {
			a = &tray.AgentInfo{Label: label}
			byLabel[label] = a
		}
		if proxy {
			a.Proxy += n
		} else {
			a.MCP += n
		}
	}
	for label, n := range c.MCP {
		add(label, n, false)
	}
	for label, n := range c.Proxy {
		add(label, n, true)
	}
	out := make([]tray.AgentInfo, 0, len(byLabel))
	for _, a := range byLabel {
		out = append(out, *a)
	}
	return out
}

// TrayDetails never shows an agent name the tray or a local record could
// not attribute to a recognized product.
func (a *App) TrayDetails() TrayDetails {
	now := time.Now()
	out := TrayDetails{State: "unsupported", Address: fmt.Sprintf("127.0.0.1:%d", registry.DefaultPort), Agents: []TrayAgent{}}
	if !a.SupportsTray() {
		return out
	}
	var agents []tray.AgentInfo
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	out.State = "stopped"
	if err == nil {
		out.Address = r.Address()
		report, err := trayAgents(r)
		switch {
		case err == nil:
			// The shared server already merged local records.
			out.State, out.ReadOnly = "running", report.ReadOnly
			out.Shared = report.Sessions
			out.Direct = max(report.MCP-report.Sessions, 0)
			out.Proxy = report.Proxy
			out.Unidentified = report.UnidentifiedMCP + report.UnidentifiedProxy
			agents = report.Agents
		case errors.Is(err, tray.ErrAgentsUnsupported):
			if n, statusErr := trayStatus(r); statusErr == nil {
				out.State, out.Legacy, out.ReadOnly, out.Shared = "running", true, true, n
			} else if errors.Is(statusErr, tray.ErrUnverified) {
				out.State = "unverified"
			}
		case errors.Is(err, tray.ErrUnverified):
			out.State = "unverified"
		}
	}
	if out.State != "running" || out.Legacy {
		agents = out.fromLocal(localCounts(now))
	}
	totals := todayByAgent(now)
	for _, m := range agents {
		if !canonical(m.Label) || m.MCP+m.Proxy <= 0 {
			continue
		}
		agent := TrayAgent{ID: agentIcons[m.Label], Name: m.Label, MCP: m.MCP, Proxy: m.Proxy}
		if !m.Since.IsZero() {
			agent.Since = m.Since.Format(time.RFC3339)
		}
		if t, ok := totals[m.Label]; ok {
			agent.Calls, agent.Saved, agent.Known = t.Calls, t.Tokens, t.Compared > 0
		}
		out.Agents = append(out.Agents, agent)
	}
	slices.SortFunc(out.Agents, func(x, y TrayAgent) int { return strings.Compare(x.Name, y.Name) })
	out.Lifetime = a.lifetime.Read(now).Label
	return out
}
