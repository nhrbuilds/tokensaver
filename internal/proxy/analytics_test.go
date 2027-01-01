package proxy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tokensaver/internal/analytics"
)

// Keep ordinary handler tests out of the developer's analytics store.
func TestMain(m *testing.M) {
	os.Setenv("TOKENSAVER_ANALYTICS", "off")
	os.Exit(m.Run())
}

func TestProxyAnalytics(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TOKENSAVER_ANALYTICS", "on")

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Query().Has("fail") {
			w.WriteHeader(http.StatusTooManyRequests)
		} else if r.URL.Query().Has("truncate") {
			w.Header().Set("Content-Length", "500")
		}
		io.WriteString(w, "private-reply")
	}))
	defer upstream.Close()
	cfg := testConfig(upstream.URL)
	route := cfg.Upstreams["test"]
	route.Normalize = true
	route.ModelOverride = "x"
	cfg.Upstreams["test"] = route
	h, err := NewHandler(cfg, testAdminToken)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()

	send := func(path, agent, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Host = cfg.Bind
		req.Header.Set("User-Agent", agent)
		req.Header.Set("Authorization", "Bearer private-key")
		rec := httptest.NewRecorder()
		if want == 0 {
			// ReverseProxy aborts a truncated stream under a real HTTP server.
			req = req.WithContext(context.WithValue(req.Context(), http.ServerContextKey, &http.Server{}))
			defer func() {
				if got := recover(); got != http.ErrAbortHandler {
					t.Fatalf("expected stream interruption, got %v", got)
				}
			}()
		}
		h.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s returned %d, want %d", path, rec.Code, want)
		}
	}
	const input = `{"model":"private-model","messages":[{"role":"assistant","content":[{"type":"tool_use","id":"z","name":"shell"}]},{"role":"user","content":[{"tool_use_id":"z","type":"tool_result","content":"private-text\u001b[0m"}]}]}`
	send("/v1/messages?private-query", "codex-cli/private-version", input, 200)
	send("/v1/messages", "private-client", `{"model":"private-model"}`, 200)
	send("/v1/messages?fail", "private-client", input, 429)
	send("/v1/messages?truncate", "private-client", input, 0)
	send("/health", "private-client", "", 404)
	send("/v1/messages", "private-client", "{}", 502)
	t.Setenv("TOKENSAVER_ANALYTICS", "off")
	send("/v1/messages", "private-client", input, 200)

	dir, err := analytics.Directory()
	if err != nil {
		t.Fatal(err)
	}
	var events []analytics.Event
	skipped, err := analytics.ReadDays(dir, func(time.Time) func(analytics.Event) {
		return func(e analytics.Event) { events = append(events, e) }
	})
	if err != nil || skipped != 0 || len(events) != 4 {
		t.Fatalf("events=%+v skipped=%d err=%v", events, skipped, err)
	}
	for _, e := range events {
		if e.Source != "proxy" || e.Tool != "proxy" || e.Project != "" || e.SavedCalls != 0 {
			t.Fatalf("unexpected proxy event %+v", e)
		}
	}
	first := events[0]
	if first.Agent != "Codex" || first.Failed || first.Filter != "transformed" || !first.Comparable ||
		first.Original != int64(len("private-text\x1b[0m")) || first.Returned != int64(len("private-text")) {
		t.Fatalf("normalized event %+v", first)
	}
	for i, e := range events[1:] {
		if e.Agent != "" || e.Failed != (i > 0) || e.Comparable || e.Filter != "" || e.Original != 0 || e.Returned != 0 {
			t.Fatalf("unexpected attribution or savings %+v", e)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil || strings.Contains(string(data), "private-") {
			t.Fatalf("unexpected analytics data %q, err=%v", data, err)
		}
	}
}
