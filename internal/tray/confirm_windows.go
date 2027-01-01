package tray

import (
	"context"
	"golang.org/x/sys/windows"
)

func confirmQuit(_ context.Context, detail string) (bool, error) {
	title, _ := windows.UTF16PtrFromString("Quit TokenSaver?")
	text, _ := windows.UTF16PtrFromString(detail + "\n\nChoose OK to quit or Cancel to keep running.")
	result, err := windows.MessageBox(0, text, title, windows.MB_OKCANCEL|windows.MB_DEFBUTTON2|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)
	if result == 0 {
		return false, err
	}
	return result == 1, nil // IDOK
}
