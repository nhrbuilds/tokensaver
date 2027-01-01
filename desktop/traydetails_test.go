package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

func stubTray(t *testing.T, agents func(registry.Registry) (tray.AgentsReport, error), status func(registry.Registry) (int, error), local presence.Counts) {
	oldA, oldS, oldL, oldT := trayAgents, trayStatus, localCounts, todayByAgent
	t.Cleanup(func() { trayAgents, trayStatus, localCounts, todayByAgent = oldA, oldS, oldL, oldT })
	trayAgents, trayStatus = agents, status
	if local.MCP == nil {
		local = presence.New()
	}
	localCounts = func(time.Time) presence.Counts { return local }
	todayByAgent = func(time.Time) map[string]analytics.Totals {
		return map[string]analytics.Totals{"Codex": {Calls: 7, Tokens: 900, Compared: 3}}
	}
	t.Setenv("HOME", t.TempDir())
}

func counts(mcp, proxy map[string]int) presence.Counts {
	c := presence.New()
	for k, n := range mcp {
		c.MCP[k] = n
	}
	for k, n := range proxy {
		c.Proxy[k] = n
	}
	return c
}

func report(r tray.AgentsReport) func(registry.Registry) (tray.AgentsReport, error) {
	return func(registry.Registry) (tray.AgentsReport, error) { return r, nil }
}

func failing(err error) func(registry.Registry) (tray.AgentsReport, error) {
	return func(registry.Registry) (tray.AgentsReport, error) { return tray.AgentsReport{}, err }
}

type want struct {
	state                          string
	legacy                         bool
	shared, direct, proxy, unknown int
	agents                         map[string][2]int
}

func check(t *testing.T, d TrayDetails, w want) {
	t.Helper()
	if d.State != w.state || d.Legacy != w.legacy || d.Shared != w.shared || d.Direct != w.direct || d.Proxy != w.proxy || d.Unidentified != w.unknown {
		t.Fatalf("details = %+v, want %+v", d, w)
	}
	if len(d.Agents) != len(w.agents) {
		t.Fatalf("agents = %+v, want %v", d.Agents, w.agents)
	}
	for i, a := range d.Agents {
		n, ok := w.agents[a.Name]
		if !ok || a.MCP != n[0] || a.Proxy != n[1] {
			t.Fatalf("agent %+v, want %v", a, w.agents)
		}
		if i > 0 && d.Agents[i-1].Name >= a.Name {
			t.Fatal("agents not sorted")
		}
	}
}

func TestTrayDetailsConnectionCombinations(t *testing.T) {
	app := &App{}
	if !app.SupportsTray() {
		t.Skip("no tray on this platform")
	}
	since := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	// Local records are already merged by a current shared server. Adding
	// them again would double-count.
	direct := counts(map[string]int{"Codex": 1, "": 1}, map[string]int{"Codex": 1})
	for _, tc := range []struct {
		name   string
		agents func(registry.Registry) (tray.AgentsReport, error)
		status func(registry.Registry) (int, error)
		local  presence.Counts
		want   want
	}{
		{"idle", report(tray.AgentsReport{ReadOnly: true}), nil, presence.Counts{}, want{state: "running"}},
		{"unidentified shared client only", report(tray.AgentsReport{Sessions: 1, MCP: 1, UnidentifiedMCP: 1}), nil, presence.Counts{},
			want{state: "running", shared: 1, unknown: 1}},
		{"same app, several sessions and both routes", report(tray.AgentsReport{Sessions: 2, MCP: 3, Proxy: 1, UnidentifiedMCP: 1,
			Agents: []tray.AgentInfo{{Label: "Codex", MCP: 2, Proxy: 1, Since: since}}}), nil, direct,
			want{state: "running", shared: 2, direct: 1, proxy: 1, unknown: 1, agents: map[string][2]int{"Codex": {2, 1}}}},
		{"several apps", report(tray.AgentsReport{Sessions: 1, MCP: 2, Agents: []tray.AgentInfo{{Label: "Kiro", MCP: 1}, {Label: "Claude Code", MCP: 1}}}), nil, presence.Counts{},
			want{state: "running", shared: 1, direct: 1, agents: map[string][2]int{"Kiro": {1, 0}, "Claude Code": {1, 0}}}},
		{"stopped with direct and proxy connections", failing(errors.New("refused")), nil,
			counts(map[string]int{"Codex": 2, "": 1, "private-name": 1}, map[string]int{"Kiro": 1}),
			want{state: "stopped", direct: 4, proxy: 1, unknown: 2, agents: map[string][2]int{"Codex": {2, 0}, "Kiro": {0, 1}}}},
		{"legacy tray with local connections", failing(tray.ErrAgentsUnsupported), func(registry.Registry) (int, error) { return 3, nil },
			counts(map[string]int{"Codex": 1}, nil),
			want{state: "running", legacy: true, shared: 3, direct: 1, agents: map[string][2]int{"Codex": {1, 0}}}},
		{"legacy tray without local connections", failing(tray.ErrAgentsUnsupported), func(registry.Registry) (int, error) { return 2, nil },
			presence.Counts{}, want{state: "running", legacy: true, shared: 2}},
		{"another program on the port", failing(tray.ErrAgentsUnsupported), func(registry.Registry) (int, error) { return 0, tray.ErrUnverified },
			counts(map[string]int{"Codex": 1}, nil), want{state: "unverified", direct: 1, agents: map[string][2]int{"Codex": {1, 0}}}},
		{"forged agent report", failing(tray.ErrUnverified), nil, presence.Counts{}, want{state: "unverified"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubTray(t, tc.agents, tc.status, tc.local)
			check(t, app.TrayDetails(), tc.want)
		})
	}
}

func TestTrayDetailsAgentFields(t *testing.T) {
	app := &App{}
	if !app.SupportsTray() {
		t.Skip("no tray on this platform")
	}
	since := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	stubTray(t, report(tray.AgentsReport{ReadOnly: true, Sessions: 2, MCP: 2, Agents: []tray.AgentInfo{{Label: "Codex", MCP: 2, Since: since}}}), nil, presence.Counts{})
	d := app.TrayDetails()
	if a := d.Agents[0]; a.ID != "codex" || a.Calls != 7 || a.Saved != 900 || !a.Known || a.Since != "2030-01-02T03:04:05Z" {
		t.Fatalf("agent = %+v", a)
	}
	if !d.ReadOnly || d.Lifetime == "" {
		t.Fatalf("details = %+v", d)
	}
}

// Refreshing the page every few seconds rereads today only after it changes.
func TestTodayCacheRereadsOnlyAfterChange(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "analytics")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2030, 5, 6, 12, 0, 0, 0, time.Local)
	path := filepath.Join(dir, now.Format(time.DateOnly)+".jsonl")
	line := `{"p":"0123456789abcdef","t":"condense","agent":"codex"}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	var c todayCache
	first := c.read(dir, now)
	if first["Codex"].Calls != 1 {
		t.Fatalf("first = %+v", first)
	}
	// Corrupt the cached map: an unchanged file must return the cached value.
	first["Codex"] = analytics.Totals{Calls: 99}
	if got := c.read(dir, now); got["Codex"].Calls != 99 {
		t.Fatal("unchanged file was scanned again")
	}
	if err := os.WriteFile(path, []byte(line+line), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.read(dir, now); got["Codex"].Calls != 2 {
		t.Fatalf("changed file not reread: %+v", got)
	}
}
