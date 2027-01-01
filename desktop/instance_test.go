package main

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/wailsapp/wails/v2/pkg/options"
	"tokensaver/internal/registry"
)

// A second Desktop launch must reach the running window, not open another.
func TestDesktopTakesSingleInstanceLock(t *testing.T) {
	opts := appOptions(new(App), fstest.MapFS{}, nil)
	if opts.Title != "TokenSaver" {
		t.Fatalf("title %q, want TokenSaver", opts.Title)
	}
	lock := opts.SingleInstanceLock
	if lock == nil || lock.UniqueId != instanceID || lock.OnSecondInstanceLaunch == nil {
		t.Fatalf("missing single-instance lock: %+v", lock)
	}
	// Before startup there is no window to focus; the handler must not panic.
	lock.OnSecondInstanceLaunch(options.SecondInstanceData{})
}

// Desktop and the CLI registrations share one broad-root rule.
func TestProjectMatchesRegistryRule(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(base, "home")
	project := filepath.Join(home, "work")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, path := range []string{string(filepath.Separator), home, base, project} {
		_, desktopErr := new(App).Project(path)
		broad, err := registry.BroadRoot(path)
		if err != nil {
			t.Fatal(err)
		}
		if (desktopErr != nil) != broad {
			t.Errorf("%s: desktop error %v, registry broad %v", path, desktopErr, broad)
		}
	}
}

func TestTrayWindowRequests(t *testing.T) {
	for _, page := range []string{"agents", "activity", "tray"} {
		if got, ok := windowRequest([]string{"desktop", page}); !ok || got != page {
			t.Fatalf("lost %q", page)
		}
	}
	for _, args := range [][]string{nil, {"desktop"}} {
		if got, ok := windowRequest(args); !ok || got != "" {
			t.Errorf("unexpected navigation for %q", args)
		}
	}
	for _, args := range [][]string{{"serve"}, {"tray"}, {"desktop", "enable"}, {"desktop", "agents", "extra"}} {
		if _, ok := windowRequest(args); ok {
			t.Errorf("unexpected window request for %q", args)
		}
	}
}

func TestTrayNavigationDuringStartup(t *testing.T) {
	app := new(App)
	opts := appOptions(app, fstest.MapFS{}, nil)
	app.nav.request("activity")
	for _, args := range [][]string{{"desktop", "agents"}, {"desktop"}, {"desktop", "unrecognized"}} {
		opts.SingleInstanceLock.OnSecondInstanceLaunch(options.SecondInstanceData{Args: args})
	}
	if got := app.WindowReady(); got != "agents" {
		t.Fatalf("pending section %q", got)
	}
	if !app.nav.request("tray") || app.WindowReady() != "" {
		t.Fatal("requests after startup should be delivered immediately")
	}
}
