package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"tokensaver/internal/launchpath"
)

//go:embed packaging/tokensaver.desktop
var linuxEntry string

// Wayland compositors resolve icons through the desktop entry matching the
// window's app ID. Portable builds only register on explicit request.
func installLauncher() error {
	exe, err := launchpath.Persistent()
	if err != nil {
		return err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	if err := writeLauncher(data, exe); err != nil {
		return err
	}
	fmt.Println("Installed", filepath.Join(data, "applications", "tokensaver.desktop"))
	return nil
}

func writeLauncher(data, exe string) error {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\x00\n\r\t") {
		return errors.New("invalid launcher path")
	}
	icon, err := ui.ReadFile("ui/icon.png")
	if err != nil {
		return err
	}
	// Exec interprets desktop string escapes first and field codes separately.
	quoted := strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "`", "\\\\`", "$", "\\\\$", "%", "%%").Replace(exe)
	entry := strings.Replace(linuxEntry, "Exec=tokensaver desktop", "Exec=\""+quoted+"\" desktop", 1)
	const mark = "X-TokenSaver-Portable=true\n"
	file := filepath.Join(data, "applications", "tokensaver.desktop")
	iconPath := filepath.Join(data, "icons", "hicolor", "128x128", "apps", "tokensaver.png")
	if err := installFile(iconPath, icon, ""); err != nil {
		return err
	}
	return installFile(file, []byte(entry+mark), mark)
}

// Refuse to replace a custom launcher or a different existing icon.
func installFile(path string, data []byte, marker string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	exists := err == nil
	if exists {
		if !info.Mode().IsRegular() || info.Size() > 65536 {
			return fmt.Errorf("refusing to replace %s", path)
		}
		old, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Equal(old, data) {
			return nil
		}
		if marker == "" || !bytes.HasSuffix(old, []byte("\n"+marker)) {
			return fmt.Errorf("refusing to replace %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tokensaver-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if exists {
		return os.Rename(tmp.Name(), path)
	}
	return os.Link(tmp.Name(), path)
}
