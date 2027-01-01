// Package presence exposes short-lived local connection counts. Only known
// product labels may leave a process. Client-supplied names are untrusted.
package presence

import (
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"tokensaver/internal/cache"
)

// Label accepts MCP implementation names and proxy User-Agent product tokens.
// Never use the raw value as a label, file name or analytics field.
func Label(raw string) string {
	if len(raw) > 512 {
		return ""
	}
	lower := strings.ToLower(strings.TrimSpace(raw))
	product, _, _ := strings.Cut(lower, "/")
	switch product {
	case "minimax code":
		return "MiniMax Code"
	case "claude desktop":
		return "Claude Desktop"
	case "vs code", "visual studio code":
		return "VS Code"
	}
	for _, token := range strings.Fields(lower) {
		product, _, _ := strings.Cut(token, "/")
		switch product {
		case "claude-code", "claude-cli", "claude_code", "claude":
			return "Claude Code"
		case "claude-desktop", "claude-ai", "claudedesktop":
			return "Claude Desktop"
		case "codex", "codex-cli", "codex_cli_rs", "codex-tui", "codex-desktop", "codex_app_server", "codex-app-server":
			return "Codex"
		case "opencode", "opencode-cli", "opencode-ai":
			return "OpenCode"
		case "minimax-code", "mcode", "minimax_code":
			return "MiniMax Code"
		case "kiro", "kiro-cli", "kiro-ide":
			return "Kiro"
		case "cursor", "cursor-vscode":
			return "Cursor"
		case "vscode", "visual-studio-code":
			return "VS Code"
		case "cline", "cline-cli", "cline-vscode":
			return "Cline"
		case "copilot", "copilot-cli", "github-copilot":
			return "Copilot"
		case "gemini", "gemini-cli":
			return "Gemini CLI"
		case "qwen", "qwen-code":
			return "Qwen Code"
		case "jetbrains", "intellij":
			return "JetBrains"
		case "zed":
			return "Zed"
		case "windsurf":
			return "Windsurf"
		case "antigravity":
			return "Antigravity"
		case "devin":
			return "Devin"
		case "vibe", "mistral-vibe":
			return "Vibe"
		case "zcode":
			return "ZCode"
		}
	}
	return ""
}

type Counts struct {
	MCP   map[string]int
	Proxy map[string]int
}

func New() Counts                     { return Counts{make(map[string]int), make(map[string]int)} }
func (c Counts) AddMCP(name string)   { c.MCP[Label(name)]++ }
func (c Counts) AddProxy(name string) { c.Proxy[Label(name)]++ }

func (c Counts) Merge(other Counts) {
	for name, n := range other.MCP {
		if n > 0 && n <= 1e6 {
			c.MCP[Label(name)] += n
		}
	}
	for name, n := range other.Proxy {
		if n > 0 && n <= 1e6 {
			c.Proxy[Label(name)] += n
		}
	}
}

// Clone returns a copy of c that shares no maps with it.
func (c Counts) Clone() Counts { return Counts{maps.Clone(c.MCP), maps.Clone(c.Proxy)} }

// Equal reports whether c and other hold the same counts. Nil and empty maps
// are equal.
func (c Counts) Equal(other Counts) bool {
	return maps.Equal(c.MCP, other.MCP) && maps.Equal(c.Proxy, other.Proxy)
}

func directory(create bool) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(home, ".tokensaver", "live")
	if (cache.Store{Dir: dir}).Check(create) != nil {
		return ""
	}
	return dir
}

const ttl = 15 * time.Second

// Publish samples outside request handling. Each process owns one private file,
// removed on clean shutdown. A crash cannot leave a permanent online agent.
func Publish(sample func() Counts) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		var path, last string
		var refreshed time.Time
		clear := func() {
			if path != "" {
				os.Remove(path)
				path = ""
				last = ""
			}
		}
		defer clear()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				current := sample()
				if len(current.MCP)+len(current.Proxy) == 0 {
					clear()
					continue
				}
				data, err := json.Marshal(current)
				if err != nil || (string(data) == last && now.Sub(refreshed) < 5*time.Second) {
					continue
				}
				dir := directory(true)
				if dir == "" {
					continue
				}
				f, err := os.CreateTemp(dir, ".pending-")
				if err != nil {
					continue
				}
				next := path
				if next == "" {
					next = f.Name() + ".live"
				}
				_, err = f.Write(data)
				if closeErr := f.Close(); err != nil || closeErr != nil || os.Rename(f.Name(), next) != nil {
					os.Remove(f.Name())
					continue
				}
				path, last, refreshed = next, string(data), now
			}
		}
	}()
	return func() { close(stop); <-done }
}

// IncludeLocal adds counts from other local servers, ignoring stale records.
func (c Counts) IncludeLocal(now time.Time) {
	dir := directory(false)
	if dir == "" {
		return
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	// Idle machines usually have no records, so skip opening the root.
	files = slices.DeleteFunc(files, func(item os.DirEntry) bool {
		name := item.Name()
		return !strings.HasPrefix(name, ".pending-") || !strings.HasSuffix(name, ".live")
	})
	if len(files) == 0 {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	for _, item := range files {
		name := item.Name()
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 {
			continue
		}
		if age := now.Sub(info.ModTime()); age > ttl || age < -ttl {
			continue
		}
		f, err := root.Open(name)
		if err != nil {
			continue
		}
		var other Counts
		if json.NewDecoder(io.LimitReader(f, 4096)).Decode(&other) == nil {
			c.Merge(other)
		}
		f.Close()
	}
}

type Summary struct {
	Agents, MCPAgents, ProxyAgents, Sessions, Connections int
	// Unknown counts connections whose client reported no recognized
	// product name. UnknownMCP and UnknownProxy split it by route.
	Unknown, UnknownMCP, UnknownProxy int
	Recent                            []string
	// Details lists recognized products sorted by label. Unknown clients
	// are only counted in Unknown.
	Details []Agent
}

// Agent is one recognized product with its connections per route. Since is
// the first update of its current uninterrupted connected run.
type Agent struct {
	Label      string
	MCP, Proxy int
	Since      time.Time
}

// Tracker counts distinct products, deduplicating clients using both routes.
// Recency is based on the latest observed transition to connected.
type Tracker struct {
	active map[string]bool
	recent []string
	since  map[string]time.Time
}

// Update is UpdateAt with the current time.
func (t *Tracker) Update(c Counts) Summary { return t.UpdateAt(c, time.Now()) }

// UpdateAt summarizes c as observed at now.
func (t *Tracker) UpdateAt(c Counts, now time.Time) Summary {
	var s Summary
	names := map[string]bool{}
	for k, n := range c.MCP {
		s.Sessions += n
		if k != "" {
			s.MCPAgents++
			names[k] = true
		}
	}
	for k, n := range c.Proxy {
		s.Connections += n
		if k != "" {
			s.ProxyAgents++
			names[k] = true
		}
	}
	s.UnknownMCP, s.UnknownProxy = c.MCP[""], c.Proxy[""]
	s.Unknown = s.UnknownMCP + s.UnknownProxy
	s.Agents = len(names)
	var arrived []string
	for k := range names {
		if !t.active[k] {
			arrived = append(arrived, k)
		}
	}
	slices.Sort(arrived)
	for _, k := range t.recent {
		if !slices.Contains(arrived, k) {
			arrived = append(arrived, k)
		}
	}
	since := make(map[string]time.Time, len(names))
	for k := range names {
		if first, ok := t.since[k]; ok {
			since[k] = first
		} else {
			since[k] = now
		}
		s.Details = append(s.Details, Agent{Label: k, MCP: c.MCP[k], Proxy: c.Proxy[k], Since: since[k]})
	}
	slices.SortFunc(s.Details, func(a, b Agent) int { return strings.Compare(a.Label, b.Label) })
	t.since = since
	t.active = names
	t.recent = arrived[:min(3, len(arrived))]
	s.Recent = slices.Clone(t.recent)
	return s
}
