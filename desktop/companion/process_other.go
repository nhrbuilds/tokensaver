//go:build !windows

package companion

import "os/exec"

func hideConsole(*exec.Cmd) {}
