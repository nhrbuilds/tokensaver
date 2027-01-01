//go:build (!linux || android) && !windows

package cli

import "errors"

func trayCommand([]string) error {
	return errors.New("the tray requires Windows or Linux with StatusNotifier support. Use tokensaver start")
}
