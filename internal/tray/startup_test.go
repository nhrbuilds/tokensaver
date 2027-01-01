//go:build (linux && !android) || windows

package tray

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestListenRecognizesExistingTray(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	existing := httptest.NewUnstartedServer(nil)
	defer existing.Close()
	r, err := registry.ProjectRegistry(existing.Listener.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	handler, cleanup, err := identify(r, http.NotFoundHandler(), new(server.TraySessions))
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	existing.Config.Handler = handler
	existing.Start()
	if l, err := listen(r); !errors.Is(err, ErrRunning) {
		if l != nil {
			l.Close()
		}
		t.Fatalf("second launch should reuse verified tray: %v", err)
	}
	existing.Close()
	// Crash recovery must work even when the old identity is still on disk.
	replacement, err := listen(r)
	if err != nil {
		t.Fatal(err)
	}
	replacement.Close()
}
