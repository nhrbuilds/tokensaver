//go:build linux && !android && (!desktop || !cgo)

package tray

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

// The static CLI does not link GTK. Only launch system dialog tools from
// fixed locations, never a command supplied by the working directory.
func confirmQuit(ctx context.Context, detail string) (bool, error) {
	const title = "Quit TokenSaver?"
	for _, command := range [][]string{
		{"/usr/bin/kdialog", "--title", "TokenSaver", "--warningcontinuecancel", title + "\n\n" + detail, "--continue-label", "Quit", "--cancel-label", "Keep Running"},
		{"/usr/bin/zenity", "--question", "--title=TokenSaver", "--text=" + title + "\n\n" + detail, "--ok-label=Quit", "--cancel-label=Keep Running", "--default-cancel", "--no-markup"},
		{"/usr/bin/xmessage", "-center", "-title", title, "-buttons", "Keep Running:1,Quit:0", "-default", "Keep Running", detail},
	} {
		if _, err := os.Stat(command[0]); err != nil {
			continue
		}
		err := exec.CommandContext(ctx, command[0], command[1:]...).Run()
		if err == nil {
			return true, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
	}
	return false, errors.New("install a system dialog tool or use TokenSaver Desktop")
}
