// TokenSaver Desktop combines a native window and the existing CLI in one executable.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	platform "runtime"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tokensaver/desktop/companion"
	"tokensaver/internal/analytics"
	"tokensaver/internal/cli"
	"tokensaver/internal/launchpath"
	"tokensaver/internal/registry"
	"tokensaver/internal/tray"
)

//go:embed ui ui/driver/driver.css ui/driver/driver.js.iife.js ui/chart/chart.umd.js
var ui embed.FS

var watchMenuBar func(context.Context)

type App struct {
	pending  *configReview
	ctx      context.Context
	nav      navigation
	lifetime analytics.LifetimeReader
}

func main() {
	if platform.GOOS == "linux" && len(os.Args) == 2 && os.Args[1] == "install-launcher" {
		if err := installLauncher(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	page, window := windowRequest(os.Args[1:])
	if !window {
		if os.Args[1] == "tray" {
			tray.OpenWindow = windowLauncher()
		}
		cli.Main()
		return
	}
	prepareWindow()

	assets, err := fs.Sub(ui, "ui")
	if err != nil {
		panic(err)
	}
	icon, err := fs.ReadFile(assets, "icon.png")
	if err != nil {
		panic(err)
	}
	app := &App{}
	app.nav.request(page)
	opts := appOptions(app, assets, icon)
	if configureSmoke != nil {
		// The isolated webview test must run beside an open Desktop window.
		opts.SingleInstanceLock = nil
		configureSmoke(opts)
	}
	if err := wails.Run(opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Set only by the native webview integration test build.
var configureSmoke func(*options.App)

// instanceID names the Desktop single-instance lock. CLI subcommands never
// reach wails.Run, so they never take it.
const instanceID = "dev.tokensaver.desktop"

// appOptions builds the window options. A second Desktop launch brings the
// existing window forward instead of opening another window and tray.
func appOptions(app *App, assets fs.FS, icon []byte) *options.App {
	return &options.App{
		Title: "TokenSaver", Width: 1080, Height: 740, MinWidth: 760, MinHeight: 540,
		BackgroundColour: options.NewRGB(250, 250, 252),
		AssetServer:      &assetserver.Options{Assets: assets},
		Linux:            &linux.Options{Icon: icon, ProgramName: "tokensaver", WebviewGpuPolicy: linux.WebviewGpuPolicyNever},
		OnStartup: func(ctx context.Context) {
			app.ctx = ctx
			if watchMenuBar != nil && configureSmoke == nil {
				go watchMenuBar(ctx)
			}
			if app.SupportsTray() {
				watchTrayQuit(ctx)
			}
		},
		Bind: []interface{}{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: instanceID,
			OnSecondInstanceLaunch: func(data options.SecondInstanceData) {
				app.secondLaunch(data.Args)
			},
		},
	}
}

// focus shows, restores and raises the window for a second launch.
func (a *App) focus() {
	if a.ctx == nil {
		return
	}
	runtime.WindowShow(a.ctx)
	runtime.WindowUnminimise(a.ctx)
	runtime.WindowSetAlwaysOnTop(a.ctx, true)
	runtime.WindowSetAlwaysOnTop(a.ctx, false)
}

// SupportsTray keeps setup on direct stdio where the shared service is unavailable.
func (a *App) SupportsTray() bool {
	return platform.GOOS == "linux" || platform.GOOS == "windows"
}

func (a *App) Version() (string, error)  { return companion.Version() }
func (a *App) Location() (string, error) { return launchpath.Persistent() }
func (a *App) AnalyticsEnabled() bool {
	switch strings.ToLower(os.Getenv("TOKENSAVER_ANALYTICS")) {
	case "0", "false", "off":
		return false
	}
	return true
}

func (a *App) ChooseProject() (string, error) {
	path, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a project folder"})
	if err != nil || path == "" {
		return "", err
	}
	return a.Project(path)
}

// Project resolves aliases before a path is used for a profile or tray registration.
func (a *App) Project(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n") {
		return "", errors.New("enter an absolute path to a project folder")
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if broad, err := registry.BroadRoot(root); err != nil {
		return "", err
	} else if broad {
		return "", registry.ErrBroadRoot
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	return root, dir.Close()
}

func (a *App) ChooseFile(root string) (string, error) {
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose a project file", DefaultDirectory: root})
	if err != nil || path == "" {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errors.New("choose a file inside the current project")
	}
	return rel, nil
}

func (a *App) Profile(root, agent string, batchOnly bool) (string, error) {
	return companion.Profile(root, agent, batchOnly)
}
func (a *App) StartTray() (string, error) {
	// The isolated webview test must never leave a background server behind.
	if configureSmoke != nil {
		return "", errors.New("tray startup disabled during smoke tests")
	}
	return companion.StartTray()
}
func (a *App) TrayStatus() (int, error) {
	r, err := registry.ProjectRegistry(registry.DefaultPort)
	if err != nil {
		return 0, err
	}
	return tray.Status(r)
}
func (a *App) Breakdown(root, period, by string) (string, error) {
	return companion.Breakdown(root, period, by)
}
func (a *App) Analytics(root, period string) (string, error) {
	return companion.Analytics(root, period)
}
func (a *App) Read(root, file, match string) (string, error) {
	return companion.Read(root, file, match)
}
func (a *App) Brief(root, task string) (string, error) {
	return companion.Brief(root, task)
}
func (a *App) Copy(text string) error { return runtime.ClipboardSetText(a.ctx, text) }

// ProjectID lets the UI associate local history with anonymized usage records.
func (a *App) ProjectID(path string) (string, error) {
	return analytics.ProjectID(path)
}

// ProjectDisplay keeps local-only names and registered roots out of Overview
// and the analytics API. A basename alone must never be used to open a folder.
type ProjectDisplay struct {
	Paths map[string]string `json:"paths"`
	Names map[string]string `json:"names"`
}

func (a *App) ProjectDisplay(ids []string) ProjectDisplay {
	out := ProjectDisplay{Paths: registry.RegisteredPaths(ids)}
	if dir, err := analytics.Directory(); err == nil {
		out.Names = analytics.LocalLabels(dir, ids)
	}
	return out
}
