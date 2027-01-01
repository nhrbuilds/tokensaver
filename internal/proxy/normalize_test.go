package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newNormalizingHandler(t *testing.T, upstream string, provider string) *Handler {
	t.Helper()
	cfg := testConfig(upstream)
	upstreamConfig := cfg.Upstreams["test"]
	upstreamConfig.Provider = provider
	upstreamConfig.Normalize = true
	cfg.Upstreams["test"] = upstreamConfig
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h
}

func TestHandlerNormalizeOptIn(t *testing.T) {
	tests := []struct {
		provider string
		body     string
	}{
		{
			provider: "anthropic",
			body:     `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"b1","name":"Bash"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"b1","content":"a\u001b[31m\n\n\nb"}]}]}`,
		},
		{
			provider: "openai",
			body:     `{"messages":[{"role":"assistant","tool_calls":[{"id":"b1","function":{"name":"Bash"}}]},{"role":"tool","tool_call_id":"b1","content":"x\u001b[32m\n\n\ny"}]}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			var gotBody string
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				gotBody = string(data)
				w.WriteHeader(http.StatusOK)
			}))
			defer upstream.Close()
			h := newNormalizingHandler(t, upstream.URL, tt.provider)
			req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(tt.body))
			req.Host = "127.0.0.1:0"
			req.ContentLength = int64(len(tt.body))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if gotBody == tt.body || strings.Contains(gotBody, `\u001b`) || len(gotBody) >= len(tt.body) {
				t.Fatalf("request was not safely normalized: %q", gotBody)
			}
			if h.Metrics()["test"].Transformed != 1 {
				t.Fatalf("transform metrics: %+v", h.Metrics()["test"])
			}
		})
	}
}

func TestHandlerNormalizeFallsBackToOriginal(t *testing.T) {
	var gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	h := newNormalizingHandler(t, upstream.URL, "anthropic")
	body := `{"messages":`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Host = "127.0.0.1:0"
	req.ContentLength = int64(len(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotBody != body {
		t.Fatalf("fallback changed body: status=%d body=%q", rec.Code, gotBody)
	}
	if h.Metrics()["test"].TransformSkips != 1 {
		t.Fatalf("skip metrics: %+v", h.Metrics()["test"])
	}
}

func TestHandlerNormalizeSkipsChunkedRequests(t *testing.T) {
	var gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	h := newNormalizingHandler(t, upstream.URL, "anthropic")
	body := `{"messages":[{"role":"assistant","content":[{"type":"tool_use","id":"b1","name":"Bash"}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"b1","content":"a\u001b[31m\n\n\nb"}]}]}`
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(body))
	req.Host = "127.0.0.1:0"
	req.ContentLength = -1
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotBody != body {
		t.Fatalf("chunked request changed: status=%d body=%q", rec.Code, gotBody)
	}
	if h.Metrics()["test"].Transformed != 0 || h.Metrics()["test"].TransformSkips != 0 {
		t.Fatalf("chunked request was buffered: %+v", h.Metrics()["test"])
	}
}
