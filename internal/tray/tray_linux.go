//go:build linux && !android

package tray

import (
	"errors"
	"syscall"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

const addressInUse = syscall.EADDRINUSE

func startTray(ready func()) (done <-chan struct{}, end func(), err error) {
	bus, err := dbus.SessionBus()
	if err != nil {
		return nil, nil, err
	}
	var active bool
	err = bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&active)
	if err != nil || !active {
		return nil, nil, errors.New("no StatusNotifier tray host detected, use tokensaver start")
	}
	start, end := systray.RunWithExternalLoop(ready, nil)
	start()
	return bus.Context().Done(), end, nil
}

func setIcon(data []byte) {
	systray.SetIcon(data)
}
