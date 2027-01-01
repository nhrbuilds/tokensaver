//go:build unix

// Package proc keeps child commands in their own process group so context
// cancellation and forwarded signals reach the whole process tree. Both the
// MCP shell tools and the run proxy need this primitive.
package proc

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Group puts the child in its own process group and kills the whole group on
// context cancellation.
func Group(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}

// Signal sends sig to the child's whole process group.
func Signal(cmd *exec.Cmd, sig os.Signal) error {
	if cmd.Process == nil {
		// A signal can arrive between registration and Start.
		return os.ErrProcessDone
	}
	s, ok := sig.(syscall.Signal)
	if !ok {
		return cmd.Process.Signal(sig)
	}
	return syscall.Kill(-cmd.Process.Pid, s)
}

// Kill terminates the child's whole process group immediately.
func Kill(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return os.ErrProcessDone
	}
	err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}

// Attach is a no-op on Unix: the process group is complete at Start.
func Attach(cmd *exec.Cmd) error { return nil }
