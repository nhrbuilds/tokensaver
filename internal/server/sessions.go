package server

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/presence"
	"tokensaver/internal/registry"
)

// projectSessions holds one project's long-lived MCP server and its HTTP
// handler for the tray.
type projectSessions struct {
	server   *mcp.Server
	handler  http.Handler
	active   int
	registry registry.Registry
}

// traySessions routes tray requests to one server per project token.
type TraySessions struct {
	mu       sync.Mutex
	projects map[string]*projectSessions
	// direct keeps one bounded retry history per project token for calls
	// without a session ID.
	direct sessionLogs
}

// Count reports initialized sessions, not unique applications. Inactive
// handlers are discarded and revoked registrations lose their live sessions.
func (t *TraySessions) Count() int {
	return t.connections(nil)
}

// Connections returns a point-in-time breakdown using the same validation
// and pruning as Count. A revoked project cannot keep a stale live agent.
func (t *TraySessions) Connections() (int, presence.Counts) {
	stats := presence.New()
	n := t.connections(&stats)
	return n, stats
}

func (t *TraySessions) connections(stats *presence.Counts) int {
	t.mu.Lock()
	projects := make(map[string]*projectSessions, len(t.projects))
	for token, p := range t.projects {
		projects[token] = p
	}
	t.mu.Unlock()
	n := 0
	for token, p := range projects {
		id, _, _ := strings.Cut(token, ".")
		e, err := p.registry.Read(id)
		valid := err == nil && e.Token == token
		for session := range p.server.Sessions() {
			if !valid {
				_ = session.Close()
			} else if init := session.InitializeParams(); init != nil && !isProbe(init) {
				n++
				if stats != nil {
					stats.AddMCP(ClientLabel(session))
				}
			}
		}
		t.prune(token, p)
	}
	return n
}

// Don't remove a handler between accepting an initialize and binding its
// session. Also prune on DELETE when there is no badge polling Count.
func (t *TraySessions) prune(token string, p *projectSessions) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.projects[token] != p || p.active != 0 {
		return
	}
	for range p.server.Sessions() {
		return
	}
	delete(t.projects, token)
}

func (t *TraySessions) acquire(r registry.Registry, e registry.Endpoint, c Config) *projectSessions {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.projects == nil {
		t.projects = make(map[string]*projectSessions)
	}
	p := t.projects[e.Token]
	if p == nil {
		s := c.Server()
		h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{SessionTimeout: 30 * time.Minute, JSONResponse: true, MaxRequestBodyBytes: 1 << 20})
		p = &projectSessions{server: s, handler: Protect(e, h), registry: r}
		t.projects[e.Token] = p
	}
	p.active++
	return p
}

func (t *TraySessions) release(token string, p *projectSessions) {
	t.mu.Lock()
	p.active--
	t.mu.Unlock()
	t.prune(token, p)
}

// TrayHandler serves every registered project on the shared tray address,
// authenticating each request against its own project token.
func TrayHandler(r registry.Registry) http.Handler {
	return SessionHandler(r, new(TraySessions))
}

// SessionHandler is TrayHandler with an explicit session registry, so the
// tray can count sessions while it runs.
func SessionHandler(r registry.Registry, sessions *TraySessions) http.Handler {
	// Bound simultaneous work independently of how many projects are registered.
	slots := make(chan struct{}, 16)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		token, valid := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
		id, _, _ := strings.Cut(token, ".")
		e, err := r.Read(id)
		if !valid || err != nil || subtle.ConstantTimeCompare([]byte(token), []byte(e.Token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "use tokensaver config with --tray", 401)
			return
		}
		if req.Method == http.MethodPost {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-req.Context().Done():
				return
			}
		}
		actual, err := filepath.EvalSymlinks(e.Root)
		if err != nil || actual != e.Root {
			http.Error(w, "project unavailable", 409)
			return
		}
		c := Config{Root: e.Root, InspectTools: true, NoCache: true}
		c.Limits.Chars, c.Limits.Lines = 8000, 200
		// Keep direct, sessionless tool calls compatible with earlier clients.
		if req.Method == http.MethodPost && req.Header.Get("Mcp-Session-Id") == "" {
			data, err := io.ReadAll(http.MaxBytesReader(w, req.Body, 1<<20))
			if err != nil {
				http.Error(w, "invalid request body", 413)
				return
			}
			req.Body = io.NopCloser(bytes.NewReader(data))
			var msg struct {
				Method string `json:"method"`
			}
			if json.Unmarshal(data, &msg) != nil || (msg.Method != "initialize" && msg.Method != "server/discover") {
				c.history = sessions.direct.forKey(e.Token)
				Handler(e, c.Server()).ServeHTTP(w, req)
				return
			}
		}
		p := sessions.acquire(r, e, c)
		defer sessions.release(e.Token, p)
		p.handler.ServeHTTP(w, req)
	})
}

// ClientLabel never exposes an arbitrary name from a remote implementation.
func ClientLabel(session mcp.Session) string {
	s, ok := session.(*mcp.ServerSession)
	if !ok || s == nil {
		return ""
	}
	init := s.InitializeParams()
	if init == nil || init.ClientInfo == nil {
		return ""
	}
	return presence.Label(init.ClientInfo.Name)
}

// ProbeClient names the MCP client used by doctor and Desktop connection
// checks. Its sessions verify access and are never counted as an agent.
const ProbeClient = "tokensaver-doctor"

func isProbe(init *mcp.InitializeParams) bool {
	return init.ClientInfo != nil && init.ClientInfo.Name == ProbeClient
}

// WatchStdio includes a direct, agent-launched process in local tray counts.
// Bridges are counted at their destination and must not publish twice.
func WatchStdio(s *mcp.Server) func() {
	return presence.Publish(func() presence.Counts {
		c := presence.New()
		for sess := range s.Sessions() {
			init := sess.InitializeParams()
			if init == nil || isProbe(init) {
				continue
			}
			c.AddMCP(ClientLabel(sess))
		}
		return c
	})
}
