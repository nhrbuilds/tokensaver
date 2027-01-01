package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const testAdminToken = "test-admin-token-with-enough-entropy"

func testConfig(upstream string) Config {
	return Config{
		Bind:            "127.0.0.1:0",
		MaxRequestBytes: 1024,
		Upstreams: map[string]Upstream{
			"test": {
				Provider:     "anthropic",
				BaseURL:      upstream,
				AllowedPaths: []string{"/v1/messages", "/v1/messages/"},
				Methods:      []string{"POST"},
			},
		},
	}
}

func newTestHandler(t *testing.T, upstream string) *Handler {
	t.Helper()
	h, err := NewHandler(testConfig(upstream), testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func TestHandlerPassThroughAndMetrics(t *testing.T) {
	var calls atomic.Int32
	var gotAuth, gotPath, gotQuery, gotBody, gotAdmin string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		gotAuth = r.Header.Get("Authorization")
		gotAdmin = r.Header.Get(AdminTokenHeader)
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		data, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		gotBody = string(data)
		w.Header().Set("X-Upstream", "yes")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, "upstream response")
	}))
	defer upstream.Close()
	h := newTestHandler(t, upstream.URL)

	req := httptest.NewRequest(http.MethodPost, "/v1/messages?trace=abc", strings.NewReader(`{"model":"test"}`))
	req.Host = "127.0.0.1:0"
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set(AdminTokenHeader, testAdminToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body)
	}
	if rec.Body.String() != "upstream response" || rec.Header().Get("X-Upstream") != "yes" {
		t.Fatalf("response changed: %+v", rec)
	}
	if gotAuth != "Bearer secret" || gotAdmin != "" || gotPath != "/v1/messages" || gotQuery != "trace=abc" || gotBody != `{"model":"test"}` {
		t.Fatalf("upstream request changed: auth=%q admin=%q path=%q query=%q body=%q", gotAuth, gotAdmin, gotPath, gotQuery, gotBody)
	}
	metrics := h.Metrics()["test"]
	if metrics.Requests != 1 || metrics.RequestBytes != int64(len(`{"model":"test"}`)) || metrics.ResponseBytes != int64(len("upstream response")) {
		t.Fatalf("unexpected metrics: %+v", metrics)
	}
}

func TestHandlerForwardingHeadersNeverReachUpstream(t *testing.T) {
	var seen map[string]string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = map[string]string{
			"xff":      r.Header.Get("X-Forwarded-For"),
			"xfh":      r.Header.Get("X-Forwarded-Host"),
			"fwd":      r.Header.Get("Forwarded"),
			"admintok": r.Header.Get(AdminTokenHeader),
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	h := newTestHandler(t, upstream.URL)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:0"
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	req.Header.Set(AdminTokenHeader, testAdminToken)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if seen["xff"] != "" || seen["xfh"] != "" || seen["fwd"] != "" || seen["admintok"] != "" {
		t.Fatalf("forwarding or admin headers reached the upstream: %v", seen)
	}
}

func TestHandlerFailsClosed(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	h := newTestHandler(t, upstream.URL)

	tests := []struct {
		name   string
		method string
		target string
		origin string
		want   int
	}{
		{"unknown route", http.MethodPost, "/v1/unknown", "", http.StatusNotFound},
		{"method not allowed", http.MethodGet, "/v1/messages", "", http.StatusNotFound},
		{"origin", http.MethodPost, "/v1/messages", "https://evil.example", http.StatusForbidden},
		{"encoded path", http.MethodPost, "/v1/%2e%2e/admin", "", http.StatusNotFound},
		{"absolute URL", http.MethodPost, "http://evil.example/v1/messages", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.target, strings.NewReader(`{}`))
			req.Host = "127.0.0.1:0"
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d: %s", rec.Code, tt.want, rec.Body)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("upstream received %d denied requests", calls.Load())
	}
}

func TestHandlerAdminAuthentication(t *testing.T) {
	h := newTestHandler(t, "https://api.anthropic.com")
	for _, token := range []string{"", "wrong"} {
		req := httptest.NewRequest(http.MethodGet, "/stats", nil)
		req.Host = "127.0.0.1:0"
		if token != "" {
			req.Header.Set(AdminTokenHeader, token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("token %q: status %d, want 401", token, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Host = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) || !strings.Contains(rec.Body.String(), TokenHash(testAdminToken)) {
		t.Fatalf("health response: %d %s", rec.Code, rec.Body)
	}
	req = httptest.NewRequest(http.MethodGet, "/stats", nil)
	req.Host = "127.0.0.1:0"
	req.Header.Set(AdminTokenHeader, testAdminToken)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requests"`) {
		t.Fatalf("stats response: %d %s", rec.Code, rec.Body)
	}
}

func TestHandlerRejectsOversizedBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	cfg.MaxRequestBytes = 8
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader("more than eight bytes"))
	req.Host = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status %d, want 413: %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "more than eight") {
		t.Fatal("error exposed request body")
	}
}
