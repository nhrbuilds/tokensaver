package cli

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func freeTestPort(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().String()
}

func TestProxyBinaryLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("TOKENSAVER_ANALYTICS", "off")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("provider credential was not preserved")
		}
		_, _ = io.WriteString(w, "lifecycle response")
	}))
	defer upstream.Close()
	proxyBind := freeTestPort(t)
	config := fmt.Sprintf("bind = %q\nmax_request_bytes = 1024\n\n[upstreams.test]\nprovider = \"anthropic\"\nbase_url = %q\nallowed_paths = [\"/v1/messages\"]\nmethods = [\"POST\"]\n", proxyBind, upstream.URL)
	configPath := filepath.Join(t.TempDir(), "proxy.toml")
	if err := os.WriteFile(configPath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}

	output, code := runBinary(t, "proxy", "start", "--config", configPath)
	if code != 0 {
		t.Fatalf("start exit %d: %s", code, output)
	}
	const prefix = "Started tokensaver proxy on http://"
	if !strings.HasPrefix(strings.TrimSpace(output), prefix) {
		t.Fatalf("unexpected start output: %q", output)
	}
	bind := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(output), prefix))
	defer func() { _, _ = runBinary(t, "proxy", "stop") }()

	if _, code := runBinary(t, "proxy", "start", "--config", configPath); code != 0 {
		t.Fatal("could not reuse matching daemon")
	}
	if _, code := runBinary(t, "proxy", "start", "--config", configPath, "--bind", freeTestPort(t)); code == 0 {
		t.Fatal("reused mismatched daemon")
	}
	output, code = runBinary(t, "proxy", "status")
	if code != 0 || !strings.Contains(output, bind) {
		t.Fatalf("status exit %d: %s", code, output)
	}
	output, code = runBinary(t, "proxy", "env")
	if code != 0 || !strings.Contains(output, "ANTHROPIC_BASE_URL") || !strings.Contains(output, bind) {
		t.Fatalf("env exit %d: %s", code, output)
	}

	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest(http.MethodPost, "http://"+bind+"/v1/messages", strings.NewReader(`{"model":"test"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer secret")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusOK || string(body) != "lifecycle response" {
		t.Fatalf("provider response %d %q", res.StatusCode, body)
	}

	output, code = runBinary(t, "proxy", "stop")
	if code != 0 {
		t.Fatalf("stop exit %d: %s", code, output)
	}
	_, code = runBinary(t, "proxy", "status")
	if code == 0 {
		t.Fatal("proxy still running after stop")
	}
}
