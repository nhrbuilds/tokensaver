package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestHandlerModelOverride(t *testing.T) {
	var gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	upstreamConfig := cfg.Upstreams["test"]
	upstreamConfig.ModelOverride = "new-model"
	cfg.Upstreams["test"] = upstreamConfig
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	body := "{\n  \"model\": \"old-model\",\n  \"messages\": []\n}"
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Host = "127.0.0.1:0"
	req.ContentLength = int64(len(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	want := strings.Replace(body, `"old-model"`, `"new-model"`, 1)
	if gotBody != want {
		t.Fatalf("got %q want %q", gotBody, want)
	}
	if h.Metrics()["test"].Routed != 1 {
		t.Fatalf("route metrics: %+v", h.Metrics()["test"])
	}
}

func TestHandlerModelOverrideRejectsUnsafeRequests(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	upstreamConfig := cfg.Upstreams["test"]
	upstreamConfig.ModelOverride = "new-model"
	cfg.Upstreams["test"] = upstreamConfig
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	for _, tt := range []struct {
		name          string
		body          string
		contentLength int64
	}{
		{"invalid JSON", `{"model":`, 7},
		{"missing model", `{"messages":[]}`, 15},
		{"chunked", `{"model":"old"}`, -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(tt.body))
			req.Host = "127.0.0.1:0"
			req.ContentLength = tt.contentLength
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status %d, want 502: %s", rec.Code, rec.Body)
			}
		})
	}
	if calls.Load() != 0 {
		t.Fatalf("unsafe routed requests reached upstream %d times", calls.Load())
	}
}
