package main

import (
	"os/exec"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"tokensaver/internal/launchpath"
)

// Accept only navigation requests. A second launch must never submit a
// form, change a setting or run a command in the existing window.
func windowRequest(args []string) (string, bool) {
	if len(args) == 0 {
		return "", true
	}
	if args[0] != "desktop" {
		return "", false
	}
	if len(args) == 1 {
		return "", true
	}
	if len(args) == 2 {
		switch args[1] {
		case "agents", "activity", "tray":
			return args[1], true
		}
	}
	return "", false
}

func windowLauncher() func(string) error {
	// Capture the durable AppImage path while the original mount is alive.
	exe, err := launchpath.Persistent()
	return func(section string) error {
		if err != nil {
			return err
		}
		args := []string{"desktop"}
		if section != "" {
			args = append(args, section)
		}
		cmd := exec.Command(exe, args...)
		prepareLaunch(cmd)
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}
}

type navigation struct {
	mu      sync.Mutex
	pending string
	ready   bool
}

func (n *navigation) request(section string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.ready && section != "" {
		n.pending = section
	}
	return n.ready
}

// WindowReady is called after the webview subscribes to navigation. Launches
// during initialization are coalesced into the most recent requested page.
func (a *App) WindowReady() string {
	n := &a.nav
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ready = true
	page := n.pending
	n.pending = ""
	return page
}

func (a *App) secondLaunch(args []string) {
	page, ok := windowRequest(args)
	if !ok || !a.nav.request(page) || a.ctx == nil {
		return
	}
	a.focus()
	if page != "" {
		runtime.EventsEmit(a.ctx, "open-section", page)
	}
}
