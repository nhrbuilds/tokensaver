package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"tokensaver/internal/condense"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/analytics"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestWorkspacePath(t *testing.T) {
	dir := t.TempDir() + string(filepath.Separator) + "with spaces"
	path := filepath.ToSlash(dir)
	if runtime.GOOS == "windows" {
		path = "/" + path
	}
	root := &mcp.Root{URI: (&url.URL{Scheme: "file", Path: path}).String()}
	if got, err := workspacePath([]*mcp.Root{root}); err != nil || got != dir {
		t.Fatalf("workspacePath = %q, %v", got, err)
	}
	for _, roots := range [][]*mcp.Root{
		nil, {nil}, {root, root},
		{{URI: "https://example.invalid/work"}},
		{{URI: "file://remote-host/work"}},
		{{URI: "file:///work?query=1"}},
		{{URI: "file:///work#fragment"}},
		{{URI: "file:relative"}},
	} {
		if _, err := workspacePath(roots); err == nil {
			t.Fatalf("accepted ambiguous or nonlocal workspace %+v", roots)
		}
	}
}

func TestAutoProfiles(t *testing.T) {
	for _, agent := range agents {
		prof := profile(registry.Endpoint{}, agent, "/opt/tokensaver", "tokensaver", profileOptions{bridgePort: 8765})
		var fields object
		switch agent {
		case "opencode":
			fields = prof["mcp"].(object)["servers"].(object)["tokensaver"].(object)
			if fields["protocol"] != "legacy" || fields["pool"] != false || fields["cwd"] != "." {
				t.Fatal("OpenCode must have one session per workspace")
			}
			args := fields["command"].([]string)
			if len(args) != 5 || args[1] != "bridge" || args[2] != "--auto" {
				t.Fatal(args)
			}
		case "codex":
			fields = prof["mcp_servers"].(object)["tokensaver"].(object)
		default:
			fields = prof["mcpServers"].(object)["tokensaver"].(object)
		}
		if agent == "opencode" {
			continue
		}
		args := fields["args"].([]string)
		if len(args) < 4 || args[0] != "bridge" || args[1] != "--auto" {
			t.Fatalf("%s: %v", agent, args)
		}
		if agent == "claude-desktop" && (len(args) != 5 || args[4] != "--workspace") {
			t.Fatal("desktop must resolve its workspace explicitly")
		}
		if _, ok := fields["headers"]; ok {
			t.Fatal("unexpected HTTP credentials")
		}
	}
}

func TestChooseWorkspace(t *testing.T) {
	a, b := t.TempDir(), canonicalDir(t, t.TempDir())
	asRoot := func(path string) *mcp.Root {
		path = filepath.ToSlash(path)
		if runtime.GOOS == "windows" {
			path = "/" + path
		}
		return &mcp.Root{URI: (&url.URL{Scheme: "file", Path: path}).String()}
	}
	if got, auto, err := chooseWorkspace([]*mcp.Root{asRoot(a), asRoot(b)}, b); err != nil || got != b || !auto {
		t.Fatalf("select advertised workspace: %q, %v, %v", got, auto, err)
	}
	if _, _, err := chooseWorkspace([]*mcp.Root{asRoot(a)}, b); err == nil {
		t.Fatal("allowed a project outside advertised roots")
	}
	if got, auto, err := chooseWorkspace(nil, b); err != nil || got != b || auto {
		t.Fatalf("fallback must require an existing registration: %q, %v, %v", got, auto, err)
	}
	if _, _, err := chooseWorkspace(nil, "relative"); err == nil {
		t.Fatal("allowed a relative project")
	}
	project, args, err := workspaceArguments([]byte(`{"project":"/work","path":"file.txt","max_lines":5}`))
	if err != nil || project != "/work" || string(args) != `{"max_lines":5,"path":"file.txt"}` {
		t.Fatalf("unexpected forwarding arguments %q %s %v", project, args, err)
	}
}

// A bridged tool call must be recorded exactly once: the tray measures the
// forwarded call, so the bridge's local server must not measure it again.
func TestWorkspaceBridgeRecordsOneEvent(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hello\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// Reserve a port for the tray endpoint long enough to build the registry.
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()

	r, err := registry.ProjectRegistry(port)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Add(root); err != nil {
		t.Fatal(err)
	}
	tray := server.HTTPServer(server.TrayHandler(r))
	l, err = net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	go tray.Serve(l)
	defer tray.Close()

	p := workspaceProxy{registry: r}
	s := (server.Config{InspectTools: true, NoCache: true, NoMeasure: true}).Server()
	s.AddReceivingMiddleware(p.dispatch)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	server, err := s.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	// Without an advertised roots capability the explicit project selects an
	// existing registration, the same fallback Claude Desktop uses.
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{},
	}).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{
		"op":      "batch",
		"project": root,
		"files":   []map[string]any{{"path": "note.txt"}},
	}})
	if err != nil || result.IsError {
		t.Fatal(result, err)
	}

	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	paths, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 {
		t.Fatalf("expected one analytics file, got %v", paths)
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("invalid analytics line %q: %v", line, err)
		}
		events = append(events, e)
	}
	if len(events) != 1 || events[0]["t"] != "batch_read" {
		t.Fatalf("expected one batch_read event, got %v", events)
	}
}

// A real SDK client remains connected to the same bridge while a tray
// restarts, loses its session map and later revokes the project.
func TestFixedBridgeRecovery(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(root, "file"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	r, err := registry.ProjectRegistry(l.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Add(root); err != nil {
		t.Fatal(err)
	}
	sessions := new(server.TraySessions)
	tray := server.HTTPServer(server.SessionHandler(r, sessions))
	go tray.Serve(l)
	defer tray.Close()
	p := &workspaceProxy{registry: r}
	defer p.shutdown()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	ss, err := p.fixedServer(root).Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	// Kiro CLI uses discovery instead of the legacy initialized notification.
	// Repeated tool listings must still produce only one live tray session.
	for range 2 {
		if _, err := client.ListTools(ctx, nil); err != nil {
			t.Fatal(err)
		}
		eventually(t, 5*time.Second, func() bool { return sessions.Count() == 1 })
	}
	read := func() error {
		result, err := client.CallTool(ctx, &mcp.CallToolParams{Name: "condense", Arguments: map[string]any{"op": "read", "path": "file"}})
		if err != nil {
			return err
		}
		if result.IsError || result.Content[0].(*mcp.TextContent).Text != "data" {
			return errors.New("failed read")
		}
		return nil
	}
	if err := read(); err != nil || sessions.Count() != 1 {
		t.Fatal("first call", err, sessions.Count())
	}
	// A failed keepalive ends the SDK session. The next call must dial a
	// new session instead of failing on the closed one.
	p.mu.Lock()
	lost := p.session
	p.mu.Unlock()
	lost.Close()
	eventually(t, 5*time.Second, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.session == nil
	})
	if err := read(); err != nil || sessions.Count() != 1 {
		t.Fatal("after lost session", err, sessions.Count())
	}
	// Exercise both a known outage and a restart between consecutive
	// calls, where the bridge only learns that its session ID expired.
	for _, outage := range []bool{true, false} {
		if err := tray.Close(); err != nil {
			t.Fatal(err)
		}
		if outage && read() == nil {
			t.Fatal("read without tray")
		}
		l, err = net.Listen("tcp4", r.Address())
		if err != nil {
			t.Fatal(err)
		}
		sessions = new(server.TraySessions)
		tray = server.HTTPServer(server.SessionHandler(r, sessions))
		go tray.Serve(l)
		defer tray.Close()
		if err := read(); err != nil || sessions.Count() != 1 {
			t.Fatal("reconnect", outage, err, sessions.Count())
		}
	}
	if err := r.Remove(root); err != nil {
		t.Fatal(err)
	}
	if n := sessions.Count(); n != 0 {
		t.Fatalf("revoked sessions still counted: %d", n)
	}
	if err := read(); err == nil {
		t.Fatal("access after revocation")
	}
}

func eventually(t *testing.T, limit time.Duration, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(limit); !cond(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within", limit)
		}
	}
}

// A tray that accepts connections but never answers must not delay
// discovery, and shutdown must cancel the dial in progress.
func TestFixedBridgeHungTray(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	r, err := registry.ProjectRegistry(l.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.Add(root); err != nil {
		t.Fatal(err)
	}
	p := &workspaceProxy{registry: r}
	defer p.shutdown()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a, b := mcp.NewInMemoryTransports()
	ss, err := p.fixedServer(root).Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	start := time.Now()
	if _, err := client.ListTools(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("discovery waited %v for the tray", d)
	}
	dialing := func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.dialing != nil
	}
	eventually(t, 5*time.Second, dialing)
	p.shutdown()
	eventually(t, time.Second, func() bool { return !dialing() })
}

func TestDoctorProbesEndpoint(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	for _, namespace := range []string{"projects", "endpoints"} {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		r, err := registry.NewRegistry(namespace, port)
		if err != nil {
			t.Fatal(err)
		}
		e, err := r.Add(root)
		if err != nil {
			t.Fatal(err)
		}
		var h http.Handler
		if namespace == "projects" {
			h = server.TrayHandler(r)
		} else {
			c := server.Config{Root: root, Limits: condense.Limits{Chars: 1000, Lines: 50}, NoCache: true}
			h = server.Handler(e, c.Server())
		}
		srv := server.HTTPServer(h)
		go srv.Serve(l)
		defer srv.Close()
		flag := "--tray"
		if namespace == "endpoints" {
			flag = "--http"
		}
		args := []string{"doctor", flag, "--root", root, "--port", strconv.Itoa(port), "--no-cache", "--inspect"}
		if out, code := runBinary(t, args...); code != 0 || !strings.Contains(out, "authenticated, condense read") || !strings.Contains(out, "ok MCP stdio session") {
			t.Fatalf("doctor failed, exit %d: %s", code, out)
		}
		if err := probeEndpoint(root, namespace, port); err != nil {
			t.Fatal(namespace, err)
		}
		if err := probeEndpoint(t.TempDir(), namespace, port); err == nil {
			t.Fatal("unregistered root passed")
		}
		if err := srv.Close(); err != nil {
			t.Fatal(err)
		}
		if out, code := runBinary(t, args...); code == 0 {
			t.Fatalf("doctor passed after shutdown: %s", out)
		}
	}
	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "*.jsonl")); len(matches) > 0 {
		t.Errorf("health check inflated savings: %v", matches)
	}
}
