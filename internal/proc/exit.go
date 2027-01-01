package proc

import (
	"errors"
	"os/exec"
	"syscall"
)

// ExitCode converts a child process error into the shell-style status used by
// tokensaver's CLI boundary. Signal termination maps to 128 plus the signal.
func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if status, ok := exitErr.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal())
		}
		return exitErr.ExitCode()
	}
	return 1
}
