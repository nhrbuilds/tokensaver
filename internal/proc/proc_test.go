package proc

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"testing"
)

func TestSignalWithoutStartedProcess(t *testing.T) {
	err := Signal(&exec.Cmd{}, os.Interrupt)
	if !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("Signal without a started process: %v, want os.ErrProcessDone", err)
	}
}

func TestExitCode(t *testing.T) {
	if got := ExitCode(nil); got != 0 {
		t.Fatalf("ExitCode(nil) = %d, want 0", got)
	}
	switch runtime.GOOS {
	case "windows":
		err := exec.Command("cmd", "/c", "exit", "7").Run()
		if got := ExitCode(err); got != 7 {
			t.Fatalf("ExitCode = %d, want 7", got)
		}
	default:
		err := exec.Command("sh", "-c", "exit 7").Run()
		if got := ExitCode(err); got != 7 {
			t.Fatalf("ExitCode = %d, want 7", got)
		}
		err = exec.Command("sh", "-c", "kill -9 $$").Run()
		if got := ExitCode(err); got != 128+9 {
			t.Fatalf("signal ExitCode = %d, want %d", got, 128+9)
		}
	}
}
