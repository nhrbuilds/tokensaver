//go:build (linux && !android) || windows

package tray

import (
	"context"
	"net/http"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"tokensaver/internal/registry"
	"tokensaver/internal/server"
)

func TestQuitClosesOnlyCurrentDesktopWindows(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err != nil {
		t.Fatal(err)
	}
	other, err := registry.ProjectRegistry(registry.DefaultPort + 1)
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var closed atomic.Int32
		window := func() {
			t.Helper()
			if err := WatchQuit(ctx, r, func() { closed.Add(1) }); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		check := func(want int32) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			if got := closed.Load(); got != want {
				t.Fatalf("closed %d windows, want %d", got, want)
			}
		}
		window()
		_, cleanup, err := identify(r, http.NotFoundHandler(), new(server.TraySessions))
		if err != nil {
			t.Fatal(err)
		}
		window() // A second Desktop instance reuses the existing tray.
		cleanup()
		if err := notifyQuit(other); err != nil {
			t.Fatal(err)
		}
		check(0) // Lost tray identity and a quit on another port.
		path, err := trayPath(r, "quit", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("quit"), 0600); err != nil {
			t.Fatal(err)
		}
		check(0) // Invalid marker.
		if err := notifyQuit(r); err != nil {
			t.Fatal(err)
		}
		window() // Reopening immediately ignores the previous quit.
		check(2)
		if err := notifyQuit(r); err != nil {
			t.Fatal(err)
		}
		check(3)
	})
}
