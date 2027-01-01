//go:build !unix && !windows

package proc

import (
	"os"
	"os/exec"
)

// Group is a no-op where the operating system offers neither process groups
// nor Job Objects.
func Group(cmd *exec.Cmd) {}

// Signal sends sig to the child process directly.
func Signal(cmd *exec.Cmd, sig os.Signal) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Signal(sig)
}

// Kill terminates the child process immediately.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	return cmd.Process.Kill()
}

// Attach is a no-op where there are no Job Objects.
func Attach(cmd *exec.Cmd) error { return nil }
