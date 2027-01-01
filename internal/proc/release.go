//go:build !windows

package proc

import "os/exec"

// Release is a no-op on platforms without Windows job handles.
func Release(cmd *exec.Cmd) {}
