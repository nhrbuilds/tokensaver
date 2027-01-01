//go:build !unix && !windows

package cli

import "os/exec"

func detachProxyCommand(*exec.Cmd) {}
