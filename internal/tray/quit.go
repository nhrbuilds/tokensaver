//go:build (linux && !android) || windows

package tray

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"os"
	"time"

	"tokensaver/internal/registry"
)

// Only a confirmed menu action rotates this private per-port marker. The
// marker survives a quick restart, but a new window ignores previous quits.
func notifyQuit(r registry.Registry) error {
	path, err := trayPath(r, "quit", true)
	if err != nil {
		return err
	}
	var marker [32]byte
	rand.Read(marker[:])
	_, err = publishPrivate(path, marker[:])
	return err
}

// WatchQuit snapshots the last quit before Desktop starts or reuses the tray.
// A crash, lost connection, or identity change never signals a window to exit.
func WatchQuit(ctx context.Context, r registry.Registry, quit func()) error {
	path, err := trayPath(r, "quit", true)
	if err != nil {
		return err
	}
	initial, err := readPrivate(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	go func() {
		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := trayPath(r, "quit", false); err != nil {
					continue
				}
				if marker, err := readPrivate(path); err == nil && !bytes.Equal(initial, marker) {
					quit()
					return
				}
			}
		}
	}()
	return nil
}
