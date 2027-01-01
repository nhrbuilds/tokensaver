package launchpath

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAppImagePath(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux packaging")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "usr/bin/tokensaver")
	image := filepath.Join(dir, "Token Saver.AppImage")
	if err := os.WriteFile(image, nil, 0755); err != nil {
		t.Fatal(err)
	}
	if resolve(exe, dir, image) != image || resolve(exe, dir+"-other", image) != exe || resolve(exe, dir, image+".missing") != exe {
		t.Fatal("unexpected portable path")
	}
}
