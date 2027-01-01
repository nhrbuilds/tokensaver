package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tokensaver/internal/route"
)

func TestRoutedSessionModelOnlyUsesOriginalUpstream(t *testing.T) {
	setupSessionTest(t)
	var gotBody string
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
	}))
	defer original.Close()
	sp, err := startRoutedSession(sessionConfig(original.URL), route.Config{}, "anthropic", "", "new-model")
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Stop()
	req, err := http.NewRequest(http.MethodPost, "http://"+sp.state.Bind+"/v1/messages", strings.NewReader(`{"model":"old-model","messages":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(gotBody, `"model":"new-model"`) {
		t.Fatalf("status=%d body=%q", res.StatusCode, gotBody)
	}
}
