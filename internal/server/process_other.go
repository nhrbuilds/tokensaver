//go:build !unix

package server

import (
	"os/exec"

	"tokensaver/internal/proc"
)

// isolate is a no-op without process groups, shared with run.
func isolate(cmd *exec.Cmd) { proc.Group(cmd) }
