package cli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
	"tokensaver/internal/version"
)

// Desktop hosts may start their child processes in a shared directory.
// Resolve a single explicit client root before sending any file requests.
func workspacePath(roots []*mcp.Root) (string, error) {
	if len(roots) != 1 || roots[0] == nil {
		return "", errors.New("open a project folder in the client or pass the absolute registered project directory")
	}
	u, err := url.Parse(roots[0].URI)
	if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && u.Host != "localhost") || u.RawQuery != "" || u.Fragment != "" || strings.HasPrefix(u.Path, "//") {
		return "", errors.New("expected a local file URI")
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	path = filepath.FromSlash(path)
	if !filepath.IsAbs(path) {
		return "", errors.New("workspace path must be absolute")
	}
	return filepath.Clean(path), nil
}

type trayTransport struct {
	base  *http.Transport
	token string
}

func (t trayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	request := req.Clone(req.Context())
	request.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(request)
}

type workspaceProxy struct {
	client      string
	registry    registry.Registry
	workspaceMu sync.Mutex
	mu          sync.Mutex
	endpoint    registry.Endpoint
	session     *mcp.ClientSession
	dialing     chan struct{}
	cancelDial  context.CancelFunc
	stopped     bool
}

// Relay a recognized product label instead of the bridge's own identity.
func (p *workspaceProxy) noteClient(req mcp.Request) {
	if name := server.ClientLabel(req.GetSession()); name != "" {
		p.mu.Lock()
		p.client = name
		p.mu.Unlock()
	}
}

var errBridgeClosed = errors.New("bridge is shutting down")

// detach forgets the current session. The caller holds mu and closes the
// result after unlocking, because closing sends a request to the tray.
func (p *workspaceProxy) detach() *mcp.ClientSession {
	s := p.session
	p.session = nil
	return s
}

func closeSession(s *mcp.ClientSession) {
	if s != nil {
		s.Close()
	}
}

// drop closes the current tray session; the next call reconnects.
func (p *workspaceProxy) drop() {
	p.mu.Lock()
	s := p.detach()
	p.mu.Unlock()
	closeSession(s)
}

// shutdown closes the session for good and cancels a dial in progress.
func (p *workspaceProxy) shutdown() {
	p.mu.Lock()
	p.stopped = true
	if p.cancelDial != nil {
		p.cancelDial()
	}
	s := p.detach()
	p.mu.Unlock()
	closeSession(s)
}

// watch forgets a session the SDK ended, for example after a failed
// keepalive, so the next call dials a new one instead of failing.
func (p *workspaceProxy) watch(s *mcp.ClientSession) {
	_ = s.Wait()
	p.mu.Lock()
	if p.session == s {
		p.session = nil
	}
	p.mu.Unlock()
}

// warm opens the tray session in the background so discovery never waits
// on the tray. At most one dial runs at a time.
func (p *workspaceProxy) warm(root string) {
	p.mu.Lock()
	idle := p.session == nil && p.dialing == nil && !p.stopped
	p.mu.Unlock()
	if idle {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _ = p.connect(ctx, root, false)
		}()
	}
}

// connect selects the session for root, dialing one if needed. Only one
// dial runs at a time and mu is never held during network I/O, so a slow
// tray cannot block other callers, their cancellation or shutdown.
func (p *workspaceProxy) connect(ctx context.Context, root string, auto bool) (*mcp.ClientSession, error) {
	e, err := p.registry.BridgeProject(root, auto)
	for {
		p.mu.Lock()
		if err != nil || p.stopped {
			stale := p.detach()
			p.mu.Unlock()
			closeSession(stale)
			if err == nil {
				err = errBridgeClosed
			}
			return nil, err
		}
		if p.session != nil && p.endpoint == e {
			session := p.session
			p.mu.Unlock()
			return session, nil
		}
		if wait := p.dialing; wait != nil {
			p.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		stale := p.detach()
		name := p.client
		if name == "" {
			name = "tokensaver-bridge"
		}
		// Bound only setup. Tool execution keeps the caller’s own deadline.
		dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		done := make(chan struct{})
		p.dialing, p.cancelDial = done, cancel
		p.mu.Unlock()
		closeSession(stale)
		session, dialErr := connectEndpoint(dialCtx, e, name)
		cancel()
		p.mu.Lock()
		p.dialing, p.cancelDial = nil, nil
		close(done)
		stopped := p.stopped
		if dialErr == nil && !stopped {
			p.endpoint, p.session = e, session
		}
		p.mu.Unlock()
		if dialErr != nil {
			return nil, dialErr
		}
		if stopped {
			session.Close()
			return nil, errBridgeClosed
		}
		go p.watch(session)
		return session, nil
	}
}

func connectEndpoint(ctx context.Context, e registry.Endpoint, clientName string) (*mcp.ClientSession, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: clientName, Version: version.Version}, &mcp.ClientOptions{KeepAlive: 10 * time.Minute})
	httpClient := &http.Client{Transport: trayTransport{&http.Transport{DisableKeepAlives: true}, e.Token}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: 2 * time.Minute}
	return client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: e.URL(), HTTPClient: httpClient, DisableStandaloneSSE: true}, &mcp.ClientSessionOptions{ProtocolVersion: "2025-06-18"})
}

// Retry only an explicit session-missing response, where the tray rejected
// the request before execution. An ambiguous failure must never replay work.
func (p *workspaceProxy) forward(ctx context.Context, root string, auto bool, params *mcp.CallToolParams) (mcp.Result, error) {
	for attempt := 0; ; attempt++ {
		session, err := p.connect(ctx, root, auto)
		if err != nil {
			return nil, err
		}
		result, err := session.CallTool(ctx, params)
		if err == nil {
			return result, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var stale *mcp.ClientSession
		p.mu.Lock()
		if p.session == session {
			stale = p.detach()
		}
		p.mu.Unlock()
		closeSession(stale)
		if attempt != 0 || !errors.Is(err, mcp.ErrSessionMissing) {
			return nil, err
		}
	}
}

// An explicit project is useful for desktop hosts without MCP roots. In
// that case it selects an existing registration only. With advertised roots,
// it may select one of those roots and may never override their boundary.
func chooseWorkspace(roots []*mcp.Root, project string) (root string, auto bool, err error) {
	if project == "" {
		root, err := workspacePath(roots)
		return root, true, err
	}
	if !filepath.IsAbs(project) {
		return "", false, errors.New("project must be an absolute directory path")
	}
	project, err = filepath.EvalSymlinks(project)
	if err != nil {
		return "", false, errors.New("project directory is unavailable")
	}
	if len(roots) == 0 {
		return project, false, nil
	}
	for _, candidate := range roots {
		path, err := workspacePath([]*mcp.Root{candidate})
		if err != nil {
			continue
		}
		path, err = filepath.EvalSymlinks(path)
		if err == nil && path == project {
			return project, true, nil
		}
	}
	return "", false, errors.New("project is outside the current client workspace")
}

// Add one optional path to the proxy's catalog without changing the tray's
// underlying tool schemas or mutating SDK-owned schema objects.
func workspaceTools(result mcp.Result) (mcp.Result, error) {
	list, ok := result.(*mcp.ListToolsResult)
	if !ok || list == nil {
		return result, nil
	}
	out := *list
	out.Tools = make([]*mcp.Tool, 0, len(list.Tools))
	for _, tool := range list.Tools {
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return nil, err
		}
		var schema map[string]any
		if err := json.Unmarshal(encoded, &schema); err != nil {
			return nil, err
		}
		properties, ok := schema["properties"].(map[string]any)
		if !ok {
			properties = make(map[string]any)
			schema["properties"] = properties
		}
		properties["project"] = map[string]string{
			"type":        "string",
			"description": "Absolute directory of an advertised or already registered project. Omit when the client supplies one workspace.",
		}
		copy := *tool
		copy.InputSchema = schema
		out.Tools = append(out.Tools, &copy)
	}
	return &out, nil
}

func workspaceArguments(raw json.RawMessage) (string, json.RawMessage, error) {
	var args map[string]json.RawMessage
	if len(raw) != 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return "", nil, err
		}
	}
	if args == nil {
		args = make(map[string]json.RawMessage)
	}
	var project string
	if value, ok := args["project"]; ok {
		if err := json.Unmarshal(value, &project); err != nil {
			return "", nil, errors.New("project must be a string")
		}
		delete(args, "project")
	}
	remaining, err := json.Marshal(args)
	return project, remaining, err
}

// Resolve roots on every call so a changed workspace cannot use a stale root.
// The local server supplies only the tool schemas. All tool execution goes
// through the authenticated tray, including analytics collection.
func (p *workspaceProxy) dispatch(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method == "tools/list" {
			result, err := next(ctx, method, req)
			if err != nil {
				return nil, err
			}
			return workspaceTools(result)
		}
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		call, ok := req.(*mcp.CallToolRequest)
		if !ok || call.Params == nil {
			return nil, errors.New("invalid tool request")
		}
		p.noteClient(req)
		p.workspaceMu.Lock()
		defer p.workspaceMu.Unlock()
		project, arguments, err := workspaceArguments(call.Params.Arguments)
		if err != nil {
			return nil, err
		}
		var advertised []*mcp.Root
		init := call.Session.InitializeParams()
		if init != nil && init.Capabilities != nil && init.Capabilities.RootsV2 != nil {
			lookup, cancel := context.WithTimeout(ctx, 5*time.Second)
			roots, err := call.Session.ListRoots(lookup, nil)
			cancel()
			if err != nil {
				p.drop()
				return nil, errors.New("could not confirm the client's workspace")
			}
			advertised = roots.Roots
		}
		root, auto, err := chooseWorkspace(advertised, project)
		if err != nil {
			p.drop()
			return nil, err
		}
		return p.forward(ctx, root, auto, &mcp.CallToolParams{Name: call.Params.Name, Arguments: arguments})
	}
}

// workspaceBridge serves stdio to the launching client and forwards every
// tool call to the authenticated tray, selecting the project per call.
func workspaceBridge(r registry.Registry) error {
	p := workspaceProxy{registry: r}
	defer p.shutdown()
	s := (server.Config{InspectTools: true, NoCache: true, NoMeasure: true}).Server()
	s.AddReceivingMiddleware(p.dispatch)
	return s.Run(context.Background(), &server.StdioTransport{})
}
