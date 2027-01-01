package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	proxyapi "tokensaver/internal/proxy"
	"tokensaver/internal/route"
)

func setupSessionTest(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("AppData", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	oldExecutable := sessionExecutable
	sessionExecutable = func() (string, error) { return buildBinary() }
	t.Cleanup(func() { sessionExecutable = oldExecutable })
}

func sessionConfig(originalURL string) proxyapi.Config {
	return proxyapi.Config{
		Bind: "127.0.0.1:0", MaxRequestBytes: 1024,
		Upstreams: map[string]proxyapi.Upstream{
			"original": {
				Provider: "anthropic", BaseURL: originalURL,
				AllowedPaths: []string{"/v1/messages"}, Methods: []string{"POST"},
			},
		},
	}
}

func TestSessionProxyExitsWhenLauncherPipeCloses(t *testing.T) {
	setupSessionTest(t)
	// Real sessions create the private directory themselves; mirror that
	// because t.TempDir() is not 0700 on every platform.
	dir, err := os.MkdirTemp("", "tokensaver-session-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, "daemon.json")
	sp, err := startSessionProxy(sessionConfig("http://127.0.0.1:1"), statePath, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The launcher holds this pipe end. Closing it must make the child shut
	// itself down and remove its private state directory.
	if err := sp.stdinWrite.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-sp.done:
		if err != nil {
			t.Fatalf("session proxy exited with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("session proxy did not exit after the launcher pipe closed")
	}
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("session state was not cleaned up: %v", err)
	}
}

func TestSessionProxyKeepsTokenOutOfFiles(t *testing.T) {
	setupSessionTest(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	sp, err := startRoutedSession(sessionConfig(upstream.URL), route.Config{}, "anthropic", "", "test-model")
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Stop()
	data, err := os.ReadFile(sp.state.StatePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), sp.state.Token) {
		t.Fatal("session state file still contains the admin token")
	}
	if _, err := os.Stat(filepath.Join(sp.dir, "admin-token")); !os.IsNotExist(err) {
		t.Fatal("transient token file was not removed by the child")
	}
}

func TestRoutedSessionRewritesAndStops(t *testing.T) {
	setupSessionTest(t)
	var originalCalls atomic.Int32
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originalCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer original.Close()
	var gotBody, gotAuth string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "routed response")
	}))
	defer target.Close()
	cfg := sessionConfig(original.URL)
	routes := route.Config{RouteTargets: map[string]route.RouteTarget{
		"cheap": {Provider: "anthropic", BaseURL: target.URL, Model: "cheap-model"},
	}}
	sp, err := startRoutedSession(cfg, routes, "anthropic", "cheap", "")
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Stop()
	statePath := sp.state.StatePath
	defaultPath, err := proxyapi.StatePath()
	if err != nil {
		t.Fatal(err)
	}
	if statePath == defaultPath || statePath == "" {
		t.Fatalf("session used shared state path %q", statePath)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	body := "{\n  \"model\": \"original-model\",\n  \"messages\": []\n}"
	req, err := http.NewRequest(http.MethodPost, "http://"+sp.state.Bind+"/v1/messages", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer original-secret")
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	want := strings.Replace(body, `"original-model"`, `"cheap-model"`, 1)
	if gotBody != want || gotAuth != "Bearer original-secret" || originalCalls.Load() != 0 {
		t.Fatalf("route mismatch: body=%q auth=%q original calls=%d", gotBody, gotAuth, originalCalls.Load())
	}
	sp.Stop()
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("session state remains: %v", err)
	}
}

func TestRoutedSessionsAreIsolated(t *testing.T) {
	setupSessionTest(t)
	newTarget := func(model string) (*httptest.Server, *string) {
		var body string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, _ := io.ReadAll(r.Body)
			body = string(data)
			w.WriteHeader(http.StatusOK)
		}))
		return server, &body
	}
	first, firstBody := newTarget("first")
	defer first.Close()
	second, secondBody := newTarget("second")
	defer second.Close()
	cfg := sessionConfig("https://api.anthropic.com")
	routes := route.Config{RouteTargets: map[string]route.RouteTarget{
		"first":  {Provider: "anthropic", BaseURL: first.URL, Model: "first-model"},
		"second": {Provider: "anthropic", BaseURL: second.URL, Model: "second-model"},
	}}
	firstSession, err := startRoutedSession(cfg, routes, "anthropic", "first", "")
	if err != nil {
		t.Fatal(err)
	}
	defer firstSession.Stop()
	secondSession, err := startRoutedSession(cfg, routes, "anthropic", "second", "")
	if err != nil {
		t.Fatal(err)
	}
	defer secondSession.Stop()
	if firstSession.state.Bind == secondSession.state.Bind || firstSession.state.Token == secondSession.state.Token {
		t.Fatal("sessions share a port or admin token")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	for _, session := range []*sessionProxy{firstSession, secondSession} {
		req, err := http.NewRequest(http.MethodPost, "http://"+session.state.Bind+"/v1/messages", strings.NewReader(`{"model":"original","messages":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	if !strings.Contains(*firstBody, "first-model") || !strings.Contains(*secondBody, "second-model") {
		t.Fatalf("routes crossed sessions: first=%q second=%q", *firstBody, *secondBody)
	}
}

func TestRoutedSessionRejectsCrossProvider(t *testing.T) {
	setupSessionTest(t)
	cfg := sessionConfig("https://api.anthropic.com")
	routes := route.Config{RouteTargets: map[string]route.RouteTarget{
		"other": {Provider: "openai", BaseURL: "https://api.openai.com", Model: "other-model"},
	}}
	if _, err := startRoutedSession(cfg, routes, "anthropic", "other", ""); err == nil {
		t.Fatal("expected cross-provider rejection")
	}
}
