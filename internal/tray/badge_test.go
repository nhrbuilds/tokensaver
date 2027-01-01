//go:build (linux && !android) || windows

package tray

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"

	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestLiveBadge(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	r, err := registry.ProjectRegistry(8765)
	if err != nil {
		t.Fatal(err)
	}
	sessions := new(server.TraySessions)
	h := server.SessionHandler(r, sessions)
	connect := func() func() {
		e, err := r.Add(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		send := func(method, id, body string) string {
			req := httptest.NewRequest(method, e.URL(), strings.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+e.Token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Mcp-Session-Id", id)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code >= 300 {
				t.Fatal(w.Code, w.Body.String())
			}
			return w.Header().Get("Mcp-Session-Id")
		}
		id := send("POST", "", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"agent","version":"1"}}}`)
		if id == "" {
			t.Fatal("missing session")
		}
		send("POST", id, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
		send("POST", id, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
		return func() { send("DELETE", id, "") }
	}
	a, b := connect(), connect()
	if n := sessions.Count(); n != 2 {
		t.Fatal(n)
	}
	a()
	if n := sessions.Count(); n != 1 {
		t.Fatal(n)
	}
	b()
	if n := sessions.Count(); n != 0 {
		t.Fatal(n)
	}
}

func TestTrayIcons(t *testing.T) {
	for _, n := range []int{0, 1, 10, 99, 100} {
		data := badgeIcon(n)
		icon := ico(data)
		if !bytes.Equal(icon[:14], []byte{0, 0, 1, 0, 1, 0, 48, 48, 0, 0, 1, 0, 32, 0}) ||
			binary.LittleEndian.Uint32(icon[14:]) != uint32(len(data)) ||
			binary.LittleEndian.Uint32(icon[18:]) != 22 || !bytes.Equal(icon[22:], data) {
			t.Fatalf("invalid ICO entry for %d sessions", n)
		}
		frame, err := png.Decode(bytes.NewReader(data))
		if err != nil || frame.Bounds().Dx() != int(icon[6]) || frame.Bounds().Dy() != int(icon[7]) ||
			bytes.Equal(data, trayIcon) != (n == 0) {
			t.Fatal(n, err)
		}
	}
}
