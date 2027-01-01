package proxy

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"tokensaver/internal/analytics"
	"tokensaver/internal/dialect"
	"tokensaver/internal/presence"
)

// AdminTokenHeader authenticates local status, metrics, and shutdown requests.
const AdminTokenHeader = "X-Tokensaver-Proxy"

const maxTransformBytes int64 = 8 << 20

// TokenHash returns a non-reversible identity check for a random admin token.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Metrics contains aggregate counters for one upstream. It contains no URLs,
// request bodies, response bodies, credentials, or other conversation text.
type Metrics struct {
	Requests       int64 `json:"requests"`
	RequestBytes   int64 `json:"request_bytes"`
	ResponseBytes  int64 `json:"response_bytes"`
	Errors         int64 `json:"errors"`
	Transformed    int64 `json:"transformed"`
	TransformSkips int64 `json:"transform_skips"`
	Routed         int64 `json:"routed"`
}

type route struct {
	name     string
	upstream Upstream
	base     *url.URL
}

// Handler serves provider routes and authenticated local administration.
type Handler struct {
	cfg        Config
	routes     []route
	adminToken string
	transport  *http.Transport

	mu       sync.Mutex
	metrics  map[string]Metrics
	clients  map[net.Conn]string
	shutdown chan struct{}
	once     sync.Once
}

// NewHandler validates cfg and constructs a proxy handler.
func NewHandler(cfg Config, adminToken string) (*Handler, error) {
	cfg = cfg.withDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if adminToken == "" {
		return nil, errors.New("proxy admin token is required")
	}
	h := &Handler{
		cfg:        cfg,
		adminToken: adminToken,
		transport:  newTransport(),
		metrics:    make(map[string]Metrics),
		shutdown:   make(chan struct{}),
	}
	names := make([]string, 0, len(cfg.Upstreams))
	for name := range cfg.Upstreams {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		upstream := cfg.Upstreams[name]
		base, err := parseBaseURL(upstream.BaseURL)
		if err != nil {
			h.Close()
			return nil, err
		}
		h.routes = append(h.routes, route{name: name, upstream: upstream, base: base})
		h.metrics[name] = Metrics{}
	}
	return h, nil
}

// Close releases idle upstream connections.
func (h *Handler) Close() {
	if h.transport != nil {
		h.transport.CloseIdleConnections()
	}
}

// Shutdown asks the serving HTTP server to stop.
func (h *Handler) Shutdown() {
	h.once.Do(func() { close(h.shutdown) })
}

// Metrics returns a snapshot keyed by upstream name.
func (h *Handler) Metrics() map[string]Metrics {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]Metrics, len(h.metrics))
	for name, metrics := range h.metrics {
		out[name] = metrics
	}
	return out
}

func (h *Handler) update(name string, update func(*Metrics)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	metrics := h.metrics[name]
	update(&metrics)
	h.metrics[name] = metrics
}

// ServeHTTP implements the provider and local administration routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("Origin")) != 0 {
		http.Error(w, "cross-origin requests are not allowed", http.StatusForbidden)
		return
	}
	// The proxy answers only requests addressed to its own bind host, the
	// same DNS-rebinding defense the MCP endpoint applies. The port is not
	// part of the check: the attack it defeats is a malicious name resolving
	// to the loopback address, and the port does not change that.
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	bindHost, _, _ := net.SplitHostPort(h.cfg.Bind)
	if host != bindHost {
		http.Error(w, "local clients only", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/health", "/stats", "/admin/shutdown":
		h.serveAdmin(w, r)
		return
	}
	if !validIncomingURL(r.URL) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	for _, route := range h.routes {
		if route.matches(r.Method, r.URL.Path) {
			agent := presence.Label(r.UserAgent())
			if conn, ok := r.Context().Value(connectionKey{}).(net.Conn); ok {
				h.mu.Lock()
				h.clients[conn] = agent
				h.mu.Unlock()
			}
			h.serveProvider(w, r, route, agent)
			return
		}
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func validIncomingURL(u *url.URL) bool {
	if u == nil || u.IsAbs() || u.Host != "" || u.User != nil || u.Path == "" || u.Path[0] != '/' {
		return false
	}
	if u.EscapedPath() != u.Path {
		return false
	}
	return validateAllowedPath(u.Path) == nil
}

func (r route) matches(method, path string) bool {
	methodAllowed := false
	for _, allowed := range r.upstream.Methods {
		if method == allowed {
			methodAllowed = true
			break
		}
	}
	if !methodAllowed {
		return false
	}
	for _, allowed := range r.upstream.AllowedPaths {
		if strings.HasSuffix(allowed, "/") {
			if strings.HasPrefix(path, allowed) {
				return true
			}
		} else if path == allowed {
			return true
		}
	}
	return false
}

func (h *Handler) serveProvider(w http.ResponseWriter, r *http.Request, route route, agent string) {
	start := time.Now()
	event := analytics.Event{Source: "proxy", Tool: "proxy", Agent: agent, Failed: true}
	var sizes dialect.ToolBytes
	h.update(route.name, func(m *Metrics) { m.Requests++ })
	body := r.Body
	if body == nil {
		body = http.NoBody
	}
	limited := http.MaxBytesReader(w, body, h.cfg.MaxRequestBytes)
	r.Body = &countingReadCloser{ReadCloser: limited, onRead: func(n int) {
		h.update(route.name, func(m *Metrics) { m.RequestBytes += int64(n) })
	}}
	routed := route.upstream.ModelOverride != "" && r.Method != http.MethodGet
	bufferable := r.ContentLength >= 0 && r.ContentLength <= maxTransformBytes
	if routed && !bufferable {
		h.routeRewriteError(w, route)
		return
	}
	if routed || (route.upstream.Normalize && bufferable) {
		data, ok := h.readRequestBody(w, r, route)
		if !ok {
			return
		}
		if routed {
			var err error
			data, err = dialect.ReplaceModel(route.upstream.Provider, data, route.upstream.ModelOverride)
			if err != nil {
				h.routeRewriteError(w, route)
				return
			}
			h.update(route.name, func(m *Metrics) { m.Routed++ })
		}
		if route.upstream.Normalize {
			data, sizes = dialect.NormalizeMeasured(route.upstream.Provider, data)
			if sizes.Original > sizes.Returned {
				h.update(route.name, func(m *Metrics) { m.Transformed++ })
			} else {
				h.update(route.name, func(m *Metrics) { m.TransformSkips++ })
			}
		}
		h.setRequestBody(r, data)
	}
	var accepted bool
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = route.base.Scheme
			pr.Out.URL.Host = route.base.Host
			pr.Out.URL.Path = pr.In.URL.Path
			pr.Out.URL.RawPath = ""
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			pr.Out.URL.ForceQuery = pr.In.URL.ForceQuery
			pr.Out.URL.User = nil
			pr.Out.Host = route.base.Host
			pr.Out.Header.Del("X-Forwarded-For")
			// A nil slice is the documented way to keep ReverseProxy from
			// populating X-Forwarded-For with the local client address.
			pr.Out.Header["X-Forwarded-For"] = nil
			// The local admin credential must never leave the machine.
			pr.Out.Header.Del(AdminTokenHeader)
		},
		Transport: h.transport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			accepted = false
			h.update(route.name, func(m *Metrics) { m.Errors++ })
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "upstream error", http.StatusBadGateway)
		},
		ModifyResponse: func(res *http.Response) error {
			accepted = res.StatusCode < http.StatusBadRequest
			if res.Body == nil {
				res.Body = http.NoBody
			}
			res.Body = &countingReadCloser{ReadCloser: res.Body, onRead: func(n int) {
				h.update(route.name, func(m *Metrics) { m.ResponseBytes += int64(n) })
			}}
			return nil
		},
	}
	// Only forwarded requests count. A failed or interrupted stream cannot
	// establish savings, even if its request was normalized.
	defer func() { analytics.Record("", event, start) }()
	proxy.ServeHTTP(w, r)
	event.Failed = !accepted || r.Context().Err() != nil
	if !event.Failed && sizes.Returned < sizes.Original {
		event.Original = sizes.Original
		event.Returned = sizes.Returned
		event.Comparable = true
		event.Filter = "transformed"
	}
}

func (h *Handler) readRequestBody(w http.ResponseWriter, r *http.Request, route route) ([]byte, bool) {
	original, readErr := io.ReadAll(r.Body)
	closeErr := r.Body.Close()
	if readErr != nil || closeErr != nil {
		h.update(route.name, func(m *Metrics) { m.Errors++ })
		var maxErr *http.MaxBytesError
		if errors.As(readErr, &maxErr) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid request body", http.StatusBadRequest)
		}
		return nil, false
	}
	return original, true
}

func (h *Handler) routeRewriteError(w http.ResponseWriter, route route) {
	h.update(route.name, func(m *Metrics) { m.Errors++ })
	http.Error(w, "routed request could not be rewritten", http.StatusBadGateway)
}

func (h *Handler) setRequestBody(r *http.Request, body []byte) {
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
}

func (h *Handler) serveAdmin(w http.ResponseWriter, r *http.Request) {
	// Health is a tokenless identity check. Status and shutdown require the
	// private token only after the caller has verified this identity.
	if r.URL.Path != "/health" && subtle.ConstantTimeCompare([]byte(r.Header.Get(AdminTokenHeader)), []byte(h.adminToken)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/health" && r.Method == http.MethodGet:
		writeJSON(w, map[string]string{"status": "ok", "token_sha256": TokenHash(h.adminToken)})
	case r.URL.Path == "/stats" && r.Method == http.MethodGet:
		writeJSON(w, h.Metrics())
	case r.URL.Path == "/admin/shutdown" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
		h.Shutdown()
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(value)
}

type countingReadCloser struct {
	io.ReadCloser
	onRead func(int)
}

func (r *countingReadCloser) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	if n > 0 && r.onRead != nil {
		r.onRead(n)
	}
	return n, err
}

func newTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	} else {
		transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	}
	transport.TLSClientConfig.MinVersion = tls.VersionTLS12
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	return transport
}
