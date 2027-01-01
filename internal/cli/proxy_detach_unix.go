//go:build unix

package cli

import (
	"os/exec"
	"syscall"
)

func detachProxyCommand(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
