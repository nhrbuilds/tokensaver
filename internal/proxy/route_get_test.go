package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHandlerModelOverrideAllowsGet(t *testing.T) {
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	upstreamConfig := cfg.Upstreams["test"]
	upstreamConfig.AllowedPaths = []string{"/v1/models"}
	upstreamConfig.Methods = []string{http.MethodGet}
	upstreamConfig.ModelOverride = "new-model"
	cfg.Upstreams["test"] = upstreamConfig
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req.Host = "127.0.0.1:0"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || calls != 1 {
		t.Fatalf("status=%d calls=%d", rec.Code, calls)
	}
}
