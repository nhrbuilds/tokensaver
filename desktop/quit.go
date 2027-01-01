package main

import (
	"context"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

func watchTrayQuit(ctx context.Context) {
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err == nil {
		err = tray.WatchQuit(ctx, r, func() { runtime.Quit(ctx) })
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Could not watch for tray quit:", err)
	}
}
