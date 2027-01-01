package cli

import (
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

func TestDetachTray(t *testing.T) {
	cmd := exec.Command(`C:\Program Files\tokensaver\tokensaver.exe`, "tray", "--foreground")
	detachTray(cmd)
	const flags = windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP
	if !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&flags != flags {
		t.Fatalf("tray must run hidden and independent of the calling console: %+v", cmd.SysProcAttr)
	}
}
