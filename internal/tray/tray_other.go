//go:build (!linux || android) && !windows

package tray

import (
	"context"
	"errors"

	"tokensaver/internal/registry"
)

var errNoTray = errors.New("the tray requires Windows or Linux with StatusNotifier support. Use tokensaver start")

// Status and WatchQuit are unavailable on direct-connection platforms.
func Status(registry.Registry) (int, error)                      { return 0, errNoTray }
func Agents(registry.Registry) (AgentsReport, error)             { return AgentsReport{}, errNoTray }
func WatchQuit(context.Context, registry.Registry, func()) error { return errNoTray }

// Run reports that the tray needs Windows or Linux with StatusNotifier support.
func Run(registry.Registry, func()) error {
	return errNoTray
}
