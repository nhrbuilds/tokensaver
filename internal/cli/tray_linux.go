//go:build linux && !android

package cli

import (
	"os/exec"
	"syscall"
)

func detachTray(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
}
