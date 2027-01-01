package tray

import (
	"errors"
	"runtime"
	"time"

	"fyne.io/systray"
	"golang.org/x/sys/windows"
)

const addressInUse = windows.WSAEADDRINUSE

func startTray(ready func()) (<-chan struct{}, func(), error) {
	initialized := make(chan struct{})
	done := make(chan struct{})
	go func() {
		// The window and its message pump must share a Windows thread.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		systray.Run(func() {
			ready()
			close(initialized)
		}, nil)
	}()
	// On a non-interactive desktop systray may log an initialization
	// error and enter the message loop without calling onReady.
	select {
	case <-initialized:
		return done, func() {
			systray.Quit()
			<-done
		}, nil
	case <-done:
		return nil, nil, errors.New("Windows tray exited during startup")
	case <-time.After(10 * time.Second):
		return nil, nil, errors.New("Windows tray startup timed out. Use tokensaver start")
	}
}

func setIcon(data []byte) {
	systray.SetIcon(ico(data))
}
