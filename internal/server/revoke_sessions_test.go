package server

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/registry"
)

type grantBearer struct {
	token string
	next  http.RoundTripper
}

func (b grantBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return b.next.RoundTrip(req)
}

// Revoking a grant closes live sessions for that folder at the next count,
// and connection probes never count as agents.
func TestRevokedGrantClosesLiveSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	r, err := registry.ProjectRegistry(srv.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	sessions := new(TraySessions)
	srv.Config.Handler = SessionHandler(r, sessions)
	srv.Start()
	connect := func(root, name string) string {
		t.Helper()
		e, err := r.Add(root)
		if err != nil {
			t.Fatal(err)
		}
		client := mcp.NewClient(&mcp.Implementation{Name: name, Version: "1"}, nil)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp",
			HTTPClient: &http.Client{Transport: grantBearer{e.Token, http.DefaultTransport}}, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		// RevokeRoot needs the exact registered path, including resolved
		// temporary-directory aliases such as /var on macOS.
		return e.Root
	}
	revoked := connect(t.TempDir(), "codex")
	connect(t.TempDir(), "claude-code")
	connect(t.TempDir(), ProbeClient)
	n, stats := sessions.Connections()
	if n != 2 || stats.MCP["Codex"] != 1 || stats.MCP["Claude Code"] != 1 || stats.MCP[""] != 0 {
		t.Fatalf("before revoke: %d %+v", n, stats)
	}
	if err := r.RevokeRoot(revoked); err != nil {
		t.Fatal(err)
	}
	n, stats = sessions.Connections()
	if n != 1 || stats.MCP["Codex"] != 0 || stats.MCP["Claude Code"] != 1 {
		t.Fatalf("after revoke: %d %+v", n, stats)
	}
}
