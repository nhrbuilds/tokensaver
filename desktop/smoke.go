//go:build desktopsmoke

package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

//go:embed smoke.js
var smokeJS string

func init() {
	configureSmoke = func(opts *options.App) {
		opts.OnDomReady = func(ctx context.Context) {
			runtime.EventsOnce(ctx, "smoke-finished", func(args ...interface{}) {
				fmt.Println("Desktop smoke:", args[0])
				runtime.Quit(ctx)
			})
			path, _ := json.Marshal(os.Getenv("SMOKE_PROJECT"))
			other, _ := json.Marshal(os.Getenv("SMOKE_OTHER"))
			runtime.WindowExecJS(ctx, "("+smokeJS+")("+string(path)+","+string(other)+")")
		}
	}
}
