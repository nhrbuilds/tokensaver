package main

import (
	"golang.org/x/sys/windows"
	"os/exec"
	"syscall"
)

// Keep console semantics for CLI calls, detach only when opening a window.
func prepareWindow() {
	syscall.NewLazyDLL("kernel32.dll").NewProc("FreeConsole").Call()
}

// Avoid a console flash when the tray starts a new desktop process.
func prepareLaunch(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
