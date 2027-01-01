//go:build windows

package proc

import (
	"os"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// jobs maps each live command to its Job Object handle.
var (
	jobsMu sync.Mutex // A handle must not be closed while in use.
	jobs   = make(map[*exec.Cmd]windows.Handle)
)

// Release closes a command's job after Wait or a failed Start.
func Release(cmd *exec.Cmd) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	if h, ok := jobs[cmd]; ok {
		delete(jobs, cmd)
		windows.CloseHandle(h)
	}
}

// Group puts the child into a Job Object so context cancellation and a
// forwarded termination signal kill the whole tree, including grandchildren
// that Unix would leave orphaned behind a killed process group.
// JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE also cleans up the tree if tokensaver
// itself dies hard; the trade-off is that a grandchild that daemonises is
// killed with it.
func Group(cmd *exec.Cmd) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}
	if _, err := windows.SetInformationJobObject(job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return
	}
	jobsMu.Lock()
	jobs[cmd] = job
	jobsMu.Unlock()
	cmd.Cancel = func() error { return terminate(cmd) }
	if cmd.WaitDelay == 0 {
		// If the Cancel path fails to kill the tree, Wait must not block
		// forever behind unclosed output pipes.
		cmd.WaitDelay = 5 * time.Second
	}
}

// Signal stops the child's whole tree. Windows cannot deliver POSIX signals
// to another process tree, so every forwarded signal means "terminate".
func Signal(cmd *exec.Cmd, sig os.Signal) error {
	return terminate(cmd)
}

// Attach assigns an already-started process to its job, so a tree that
// forks grandchildren is covered even when it dies before any termination
// is requested. It must be called after Start, and it reports the
// assignment error so a failed attach is visible instead of silent: the
// caller then knows the tree is not covered.
func Attach(cmd *exec.Cmd) error {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	job, ok := jobs[cmd]
	if !ok || cmd.Process == nil {
		return nil
	}
	ph, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false, uint32(cmd.Process.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ph)
	return windows.AssignProcessToJobObject(job, ph)
}

// Kill terminates the child's whole tree immediately.
func Kill(cmd *exec.Cmd) error {
	return terminate(cmd)
}

// terminate stops the job and covers a child that has not been assigned yet.
func terminate(cmd *exec.Cmd) error {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	job, ok := jobs[cmd]
	if !ok {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		return cmd.Process.Kill()
	}
	// Even if assignment fails (or cancellation races Start), terminate
	// the direct process too. Terminating an empty job can succeed.
	err := windows.TerminateJobObject(job, 1)
	if cmd.Process != nil {
		if killErr := cmd.Process.Kill(); killErr != nil && killErr != os.ErrProcessDone && err != nil {
			return err
		}
	}
	return os.ErrProcessDone
}
