//go:build unix

package server

import (
	"os/exec"

	"tokensaver/internal/proc"
)

// isolate keeps command trees killable as one group, shared with run.
func isolate(cmd *exec.Cmd) { proc.Group(cmd) }
