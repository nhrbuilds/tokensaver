package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pelletier/go-toml/v2"
	"tokensaver/internal/filters"
	"tokensaver/internal/hooks"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
	"tokensaver/internal/version"
)

// doctor reports whether every tokensaver integration is ready: the binary
// itself, the cache, filters and their trust, the recall store, the tray
// bridge, the per-agent hooks and MCP registrations, and finally a live
// stdio MCP session. Explicit HTTP probes and stdio are required.
func doctor(c server.Config, args []string, port int, tray, http bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Printf("tokensaver %s (%s)\nroot %s\n", version.Version, exe, c.Root)
	checkPath(exe)
	cacheErr := checkCache(c)
	checkFilters(c.Root)
	recallErr := checkRecall()
	checkHooks()
	checkMCPRegistrations(c.Root)
	if port < 1 || port > 65535 {
		return errors.New("port must be 1-65535")
	}
	namespace, label := "projects", "tray"
	if http {
		namespace, label = "endpoints", "standalone"
	}
	err = probeEndpoint(c.Root, namespace, port)
	if err == nil {
		fmt.Printf("ok %s MCP on port %d (authenticated, condense read)\n", label, port)
	} else if !tray && !http {
		fmt.Printf("warn optional tray MCP on port %d: %v\n", port, err)
		err = nil
	} else {
		err = fmt.Errorf("%s MCP on port %d: %w", label, port, err)
	}
	return errors.Join(cacheErr, recallErr, err, probeStdio(exe, args))
}

func checkPath(exe string) {
	found, err := exec.LookPath("tokensaver")
	switch {
	case err != nil:
		fmt.Println("warn PATH has no tokensaver; hook rewrites expect `tokensaver run …` on PATH")
	case sameFile(found, exe):
		fmt.Println("ok PATH resolves tokensaver to", found)
	default:
		fmt.Println("warn PATH resolves tokensaver to", found, "but this binary is", exe)
	}
}

func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	ai, aerr := os.Stat(a)
	bi, berr := os.Stat(b)
	return aerr == nil && berr == nil && os.SameFile(ai, bi)
}

func checkCache(c server.Config) error {
	if c.NoCache {
		fmt.Println("ok cache disabled")
		return nil
	}
	if err := c.Store.Check(true); err != nil {
		return fmt.Errorf("fail cache: %w", err)
	}
	return checkWritable("cache", c.Store.Dir)
}

func checkWritable(label, dir string) error {
	probe, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return fmt.Errorf("fail %s: %w", label, err)
	}
	if err := errors.Join(probe.Close(), os.Remove(probe.Name())); err != nil {
		return fmt.Errorf("fail %s: %w", label, err)
	}
	fmt.Println("ok", label, "writable", dir)
	return nil
}

func checkFilters(root string) {
	r := registryAt(root)
	if problems := r.Problems(); len(problems) > 0 {
		for _, p := range problems {
			fmt.Println("warn filter:", p)
		}
	}
	for _, w := range r.Warnings() {
		fmt.Println("warn filter:", w)
	}
	if n := len(r.Entries()); n > 0 {
		fmt.Printf("ok %d filters loaded\n", n)
	} else {
		fmt.Println("ok no filters loaded (generic condenser only)")
	}
	checkTrust(root)
}

func checkTrust(dir string) {
	data, err := filters.ProjectFilters(dir)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		fmt.Println("warn project filters unreadable:", err)
		return
	}
	trustDir, err := filters.DefaultTrustDir()
	if err != nil {
		return
	}
	trust := filters.Trust{Dir: trustDir}
	if trust.Granted(dir, data) {
		fmt.Println("ok project filters trusted")
	} else {
		fmt.Println("warn project filters exist but are not trusted; run `tokensaver trust` to enable them")
	}
}

func checkRecall() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".tokensaver", "recall")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("fail recall store: %w", err)
	}
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("fail recall store: expected a directory at %s", dir)
	}
	return checkWritable("recall store", dir)
}

// Only probe existing, project-specific registrations. A listening
// socket alone says nothing about MCP, credentials or filesystem access.
func probeEndpoint(root, namespace string, port int) error {
	r, err := registry.NewRegistry(namespace, port)
	if err != nil {
		return err
	}
	e, err := r.BridgeProject(root, false)
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("no registration for this project and port")
	}
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return ProbeEndpoint(ctx, e)
}

func checkHooks() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	checkHookFile("claude", filepath.Join(home, ".claude", "settings.json"), true)
	codexHooks := filepath.Join(home, ".codex", "hooks.json")
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		codexHooks = filepath.Join(dir, "hooks.json")
	}
	checkHookFile("codex", codexHooks, false)
	checkHookFile("gemini", filepath.Join(home, ".gemini", "settings.json"), false)
	copilotHooks, err := copilotHooksFile("user")
	if err == nil {
		checkCopilotHook(copilotHooks)
	}
	if plugin, err := opencodePluginFile(); err == nil {
		if _, err := os.Stat(plugin); err == nil {
			fmt.Println("ok opencode plugin installed in", plugin)
		}
	}
}

// checkHookFile reports one agent's hook status. A hook whose embedded
// binary path no longer exists is stale: an upgrade or a move broke it.
func checkHookFile(agent, path string, warnWhenMissing bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		if warnWhenMissing {
			fmt.Printf("warn no %s hook in %s (run `tokensaver init --agent %s` to install)\n", agent, path, agent)
		}
		return
	}
	found, stale := "", ""
	for _, command := range hookCommandsIn(data) {
		if found == "" {
			found = command
		}
		if exe := hookCommandExe(command); exe != "" {
			if _, err := os.Stat(exe); err != nil {
				stale = command
			}
		}
	}
	switch {
	case stale != "":
		fmt.Printf("warn %s hook points at a missing binary: %s (re-run `tokensaver init --agent %s`)\n", agent, stale, agent)
	case found != "":
		fmt.Printf("ok %s hook installed in %s\n", agent, path)
	default:
		fmt.Printf("warn %s settings exist but have no tokensaver entry\n", agent)
	}
}

// hookCommandsIn returns the command strings of every tokensaver hook entry
// in a settings document, in either the PreToolUse (claude, codex, copilot)
// or BeforeTool (gemini) group.
func hookCommandsIn(data []byte) []string {
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		return nil
	}
	hooksMap, _ := settings["hooks"].(map[string]any)
	var out []string
	for _, key := range []string{"PreToolUse", "BeforeTool"} {
		group, _ := hooksMap[key].([]any)
		for _, e := range group {
			entry, ok := e.(map[string]any)
			if !ok || !hooks.IsOurs(entry) {
				continue
			}
			for _, h := range entry["hooks"].([]any) {
				if hook, ok := h.(map[string]any); ok {
					if command, ok := hook["command"].(string); ok && hooks.IsHook(command, "claude", "codex", "gemini", "cursor", "vibe", "copilot") {
						out = append(out, command)
					}
				}
			}
		}
	}
	return out
}

// hookCommandExe extracts the executable from a hook command line, quoted or
// bare, or "" when it cannot be told.
func hookCommandExe(command string) string {
	first := hooks.HookExecutable(command)
	if strings.ContainsRune(first, '/') || strings.ContainsRune(first, '\\') {
		return first
	}
	return ""
}

// checkCopilotHook reports the dedicated hooks file's status.
func checkCopilotHook(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var settings map[string]any
	if json.Unmarshal(data, &settings) != nil {
		fmt.Println("warn copilot hooks file is not valid JSON:", path)
		return
	}
	if copilotFileIsOurs(settings) {
		fmt.Println("ok copilot hook installed in", path, "(experimental: rewrite field not verified live)")
	}
}

// findHook reports whether a settings document contains a tokensaver hook
// group under hooks.PreToolUse, and the path that answered.
func findHook(path string) (bool, string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, path
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return false, path
	}
	hooksAll, _ := settings["hooks"].(map[string]any)
	pre, _ := hooksAll["PreToolUse"].([]any)
	for _, e := range pre {
		entry, ok := e.(map[string]any)
		if !ok {
			continue
		}
		if hooks.IsOurs(entry) {
			return true, path
		}
	}
	return false, path
}

func checkMCPRegistrations(root string) {
	if path, err := kiroProjectFile(root, "settings", "mcp.json"); err == nil && hasJSONServer(path, "mcpServers") {
		fmt.Println("ok kiro MCP entry found in", path)
	}
	for _, agent := range []string{"claude", "opencode"} {
		name := ".mcp.json"
		if agent == "opencode" {
			name = "opencode.json"
		}
		path := filepath.Join(root, name)
		if hasJSONServer(path, mcpJSONKey(agent)) {
			fmt.Println("ok", agent, "MCP entry found in", path)
		}
	}
	user, _ := mcpFile("codex", "user")
	project := filepath.Join(root, ".codex", "config.toml")
	paths := []string{project}
	if user != "" && user != project {
		paths = append(paths, user)
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var doc map[string]any
		if toml.Unmarshal(data, &doc) != nil {
			fmt.Println("warn invalid Codex TOML in", path)
			continue
		}
		servers, _ := doc["mcp_servers"].(map[string]any)
		if _, ok := servers[mcpServerName].(map[string]any); ok {
			fmt.Println("ok codex MCP entry found in", path)
		}
	}
}

// hasJSONServer reports whether a JSON document maps key to a server map
// containing the tokensaver entry.
func hasJSONServer(path, key string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil || doc == nil {
		return false
	}
	servers, err := mcpServerMap(doc, key)
	if err != nil {
		return false
	}
	_, ok := servers[mcpServerName].(map[string]any)
	return ok
}

func probeStdio(exe string, args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := ProbeStdio(ctx, exe, args, os.Stderr); err != nil {
		return err
	}
	fmt.Println("ok MCP stdio session (condense read)")
	return nil
}

// ProbeStdio starts exe serve with args, as an agent would, and performs a
// condense read that returns no project contents. Cancelling ctx stops the
// child process. Server diagnostics are written to stderr.
func ProbeStdio(ctx context.Context, exe string, args []string, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, exe, append([]string{"serve"}, args...)...)
	cmd.Stderr = stderr
	cmd.WaitDelay = 2 * time.Second
	client := mcp.NewClient(&mcp.Implementation{Name: server.ProbeClient, Version: version.Version}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	defer session.Close()
	if err := probeTools(ctx, session); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("MCP stdio: %w", err)
	}
	return nil
}

// ProbeEndpoint performs the same authenticated read through a registered
// tray or standalone endpoint. It is not counted as a connected agent.
func ProbeEndpoint(ctx context.Context, e registry.Endpoint) error {
	session, err := connectEndpoint(ctx, e, server.ProbeClient)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("MCP initialization failed, check the running server, port and project registration")
	}
	defer session.Close()
	err = probeTools(ctx, session)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func probeTools(ctx context.Context, session *mcp.ClientSession) error {
	init := session.InitializeResult()
	if init == nil || init.ServerInfo == nil || init.ServerInfo.Name != "tokensaver" {
		return errors.New("unexpected MCP server")
	}
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		return errors.New("MCP tool discovery failed")
	}
	for _, tool := range list.Tools {
		if tool.Name != "condense" {
			continue
		}
		// This literal cannot occur in a single directory entry. No
		// project contents need to be displayed or sent anywhere.
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Meta: mcp.Meta{"tokensaver/doctor": true}, Arguments: map[string]any{"op": "read", "path": ".", "match": "/tokensaver/doctor"}})
		if err != nil || res == nil || res.IsError || len(res.Content) == 0 {
			return errors.New("condense read failed, check project permissions and output limits")
		}
		return nil
	}
	return errors.New("MCP server did not advertise condense")
}
