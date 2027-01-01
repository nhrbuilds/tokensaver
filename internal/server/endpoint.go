package server

import (
	"context"
	"crypto/subtle"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"tokensaver/internal/registry"
	"tokensaver/internal/version"
)

// Handler serves one project's MCP server over streamable HTTP, protected by
// the project's own token.
func Handler(e registry.Endpoint, s *mcp.Server) http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 1 << 20,
	})
	return Protect(e, h)
}

// Protect keeps each project's credentials separate even when reusing the
// same port: only the project's own token and host are accepted.
func Protect(e registry.Endpoint, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != e.Address || r.Header.Get("Origin") != "" {
			http.Error(w, "local MCP clients only", 403)
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+e.Token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "use tokensaver config to include authorization", 401)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// HTTPServer is the shared HTTP server configuration for start and the tray.
func HTTPServer(h http.Handler) *http.Server {
	return &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute, IdleTimeout: time.Minute}
}

// Start serves one project over loopback HTTP until ctx is done. onReady is
// called once the endpoint is listening so the CLI can print connection
// guidance with the credentials it just created.
func Start(ctx context.Context, c Config, port int, onReady func(registry.Endpoint)) error {
	e, err := LocalEndpoint(c.Root, port)
	if err != nil {
		return err
	}
	c.Root = e.Root
	l, err := net.Listen("tcp4", e.Address)
	if err != nil {
		return fmt.Errorf("%w (try start --port with a different port)", err)
	}
	defer l.Close()
	srv := HTTPServer(Handler(e, c.Server()))
	log.Printf("tokensaver %s | Streamable HTTP %s\nRead root %q | shell and cache off | Ctrl+C to stop", version.Version, e.URL(), e.Root)
	if onReady != nil {
		onReady(e)
	}
	result := make(chan error, 1)
	go func() { result <- srv.Serve(l) }()
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		timeout, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(timeout); err != nil {
			return srv.Close()
		}
		return nil
	}
}

// LocalEndpoint registers a project for a standalone start or a config
// profile and returns its credentials.
func LocalEndpoint(root string, port int) (registry.Endpoint, error) {
	r, err := registry.NewRegistry("endpoints", port)
	if err != nil {
		return registry.Endpoint{}, err
	}
	e, err := r.Add(root)
	if err != nil {
		return registry.Endpoint{}, err
	}
	// Add may return a record from a previous version. Keep it available
	// for management, but never start or advertise a broad HTTP endpoint.
	if broad, err := registry.BroadRoot(e.Root); err != nil {
		return registry.Endpoint{}, err
	} else if broad {
		return registry.Endpoint{}, fmt.Errorf("%w: %s", registry.ErrBroadRoot, e.Root)
	}
	return e, nil
}
