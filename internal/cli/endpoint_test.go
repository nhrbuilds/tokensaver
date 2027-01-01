package cli

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"tokensaver/internal/condense"
	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestHTTPAndProfiles(t *testing.T) {
	t.Setenv("TOKENSAVER_ANALYTICS", "on")
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.WriteFile(filepath.Join(dir, "sample"), []byte("test evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	e, err := server.LocalEndpoint(dir, 8765)
	if err != nil {
		t.Fatal(err)
	}
	other, err := server.LocalEndpoint(dir, 8766)
	if err != nil || other.Token == e.Token {
		t.Fatal("expected separate keys", err)
	}
	output := filepath.Join(home, "profiles.json")
	args := []string{"all", "--root", dir, "--output", output}
	if err := configCommand(args); err != nil {
		t.Fatal(err)
	}
	if err := configCommand(args); err == nil {
		t.Fatal("overwrote existing file")
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var profiles map[string]json.RawMessage
	if err := json.Unmarshal(data, &profiles); err != nil {
		t.Fatal(err)
	}
	for _, agent := range agents {
		text := string(profiles[agent])
		if agent == "claude-desktop" {
			if strings.Contains(text, e.Token) || !strings.Contains(text, "--no-cache") {
				t.Fatal(agent)
			}
		} else if !strings.Contains(text, e.URL()) || !strings.Contains(text, "Bearer "+e.Token) {
			t.Fatal(agent)
		}
	}
	c := server.Config{Root: dir, NoCache: true, InspectTools: true, Limits: condense.Limits{Chars: 256, Lines: 20}}
	h := server.Handler(e, c.Server())
	post := func(token, host, origin, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest("POST", e.URL(), strings.NewReader(body))
		req.Host = host
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("got %d, want %d: %s", w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	post(other.Token, e.Address, "", "", 401)
	post(e.Token, "example.org", "", "", 403)
	post(e.Token, e.Address, "https://example.org", "", 403)
	tools := post(e.Token, e.Address, "", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 200)
	if !strings.Contains(tools, "condense") || strings.Contains(tools, "cached_read") {
		t.Fatal(tools)
	}
	call := post(e.Token, e.Address, "", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"condense","arguments":{"op":"read","path":"sample"}}}`, 200)
	report := post(e.Token, e.Address, "", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"condense","arguments":{"op":"analytics","by":"tool"}}}`, 200)
	if !strings.Contains(report, "condensed_read") || strings.Contains(report, dir) {
		t.Fatal("incorrect HTTP analytics response", report)
	}
	if !strings.Contains(call, "test evidence") {
		t.Fatal(call)
	}
}

func TestStdioProfiles(t *testing.T) {
	e := registry.Endpoint{Root: "/my project", Token: "private-key"}
	for _, agent := range agents {
		prof := profile(e, agent, "/my bin/tokensaver", "tokensaver", profileOptions{stdio: true})
		data, err := json.Marshal(prof)
		if err != nil {
			t.Fatal(err)
		}
		if agent == "codex" {
			data = codexTOML(prof, "tokensaver")
		}
		if !strings.Contains(string(data), e.Root) || !strings.Contains(string(data), "/my bin/tokensaver") || strings.Contains(string(data), e.Token) {
			t.Fatal(agent)
		}
	}
}
