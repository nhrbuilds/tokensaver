package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/presence"
)

func TestServeRequestAndAdminShutdown(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("TOKENSAVER_ANALYTICS", "off")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "provider response")
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan State, 1)
	done := make(chan error, 1)
	go func() {
		done <- Serve(ctx, cfg, State{Bind: cfg.Bind, Token: testAdminToken}, func(state State) {
			ready <- state
		})
	}()
	var state State
	select {
	case state = <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("proxy did not become ready")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest(http.MethodPost, "http://"+state.Bind+"/v1/messages", strings.NewReader(`{"model":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("User-Agent", "claude-cli/1.2.3")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || string(body) != "provider response" {
		t.Fatalf("response %d %q", res.StatusCode, body)
	}

	waitForProxy := func(want int) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			counts := presence.New()
			counts.IncludeLocal(time.Now())
			if counts.Proxy["Claude Code"] == want && len(counts.Proxy) == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(counts)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitForProxy(1)
	client.CloseIdleConnections()
	waitForProxy(0)
	req, err = http.NewRequest(http.MethodPost, "http://"+state.Bind+"/admin/shutdown", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(AdminTokenHeader, testAdminToken)
	res, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("shutdown status %d", res.StatusCode)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("proxy did not shut down")
	}
	if _, err := ReadState(); !os.IsNotExist(err) {
		t.Fatalf("state file still exists: %v", err)
	}
}
