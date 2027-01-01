//go:build desktop

package main

// The native file picker references UTType on macOS.

// #cgo LDFLAGS: -framework UniformTypeIdentifiers
// #include <stdlib.h>
// void tokenSaverScheduleIcon(void);
// void tokenSaverSavings(const char *, const char *);
import "C"
import (
	"context"
	"tokensaver/internal/analytics"
	"unsafe"
)

func init() {
	watchMenuBar = func(ctx context.Context) {
		analytics.WatchLifetime(ctx, func(v analytics.Lifetime) {
			label, compact := C.CString(v.Label), C.CString(v.Compact)
			C.tokenSaverSavings(label, compact)
			C.free(unsafe.Pointer(label))
			C.free(unsafe.Pointer(compact))
		})
	}
}

// The desktop path runs before Wails starts the AppKit event loop.
func prepareWindow() { C.tokenSaverScheduleIcon() }
