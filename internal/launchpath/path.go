// Package launchpath resolves the durable executable for generated client settings.
package launchpath

import (
	"os"
	"path/filepath"
	"runtime"
)

// Persistent returns the AppImage file when running inside our AppDir. A
// mounted (or extracted) executable disappears once the app exits.
func Persistent() (string, error) {
	exe, err := os.Executable()
	if err != nil || runtime.GOOS != "linux" {
		return exe, err
	}
	return resolve(exe, os.Getenv("APPDIR"), os.Getenv("APPIMAGE")), nil
}

func resolve(exe, dir, image string) string {
	if !filepath.IsAbs(dir) || !filepath.IsAbs(image) || filepath.Join(dir, "usr", "bin", "tokensaver") != exe {
		return exe
	}
	if info, err := os.Stat(image); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
		return image
	}
	return exe
}
