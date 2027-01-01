package cli

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	proxyapi "tokensaver/internal/proxy"
)

func TestCheckProxyDoesNotSendTokenOnIdentityMismatch(t *testing.T) {
	var gotAdmin string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAdmin = r.Header.Get(proxyapi.AdminTokenHeader)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","token_sha256":"wrong"}`))
	}))
	defer server.Close()
	state := proxyapi.State{Bind: strings.TrimPrefix(server.URL, "http://"), Token: "a-token-with-enough-entropy"}
	if err := checkProxy(state); err == nil {
		t.Fatal("expected identity mismatch")
	}
	if gotAdmin != "" {
		t.Fatal("admin token was sent before identity verification")
	}
}
