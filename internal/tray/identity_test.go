//go:build (linux && !android) || windows

package tray

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"

	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestTrayIdentity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	srv := httptest.NewUnstartedServer(nil)
	defer srv.Close()
	r, err := registry.ProjectRegistry(srv.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	handler, cleanup, err := identify(r, http.NotFoundHandler(), new(server.TraySessions))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	path, err := identityPath(r, false)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(path)
	if err != nil || len(key) != 32 {
		t.Fatal("expected a 32-byte identity key", err)
	}
	if info, err := os.Stat(path); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatal("expected a private identity key", err)
	}

	// A replacement tray rotates the key. Late cleanup from the previous
	// instance must leave the new identity intact.
	current, remove, err := identify(r, http.NotFoundHandler(), new(server.TraySessions))
	if err != nil {
		t.Fatal(err)
	}
	defer remove()
	cleanup()
	newKey, err := os.ReadFile(path)
	if err != nil || bytes.Equal(key, newKey) {
		t.Fatal("expected a replacement key", err)
	}

	anonymous := httptest.NewRequest(http.MethodGet, statusPath, nil)
	anonymous.Header.Set("Tokensaver-Challenge", strings.Repeat("0", 64))
	rec := httptest.NewRecorder()
	current.ServeHTTP(rec, anonymous)
	if rec.Code != http.StatusNotFound || rec.Header().Get("Tokensaver-Sessions") != "" || rec.Header().Get("Tokensaver-Proof") != "" {
		t.Fatal("anonymous caller received tray status")
	}

	var mu sync.Mutex
	var replay http.Header
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if req.Header.Get("Authorization") != "" || req.ContentLength != 0 ||
			strings.Contains(fmt.Sprint(req.URL, req.Header), hex.EncodeToString(newKey)) {
			t.Error("probe sent credentials")
		}
		switch {
		case replay == nil:
			handler.ServeHTTP(w, req)
			replay = make(http.Header)
		case len(replay) == 0:
			current.ServeHTTP(w, req)
			replay = w.Header().Clone()
		default:
			for name, values := range replay {
				w.Header()[name] = values
			}
			w.WriteHeader(http.StatusNoContent)
		}
	})
	srv.Start()
	if _, err := Status(r); err == nil {
		t.Fatal("accepted a listener with a stale key")
	}
	if n, err := Status(r); err != nil || n != 0 {
		t.Fatalf("status = %d, %v", n, err)
	}
	if _, err := Status(r); err == nil {
		t.Fatal("accepted a replayed response")
	}
	remove()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("identity cleanup: %v", err)
	}
}
