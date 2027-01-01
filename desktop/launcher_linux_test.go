package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLauncherIdentity(t *testing.T) {
	data := t.TempDir()
	exe := filepath.Join(data, "Apps with spaces", "TokenSaver 100%.AppImage")
	for _, name := range []string{"/old/tokensaver", exe, exe} {
		if err := writeLauncher(data, name); err != nil {
			t.Fatal(err)
		}
	}
	id := appOptions(new(App), ui, nil).Linux.ProgramName
	path := filepath.Join(data, "applications", id+".desktop")
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"StartupWMClass=" + id, "Icon=" + id, "Exec=\"" + strings.ReplaceAll(exe, "%", "%%") + "\" desktop"} {
		if !strings.Contains(string(file), "\n"+line+"\n") {
			t.Fatal(string(file))
		}
	}
	icon, err := os.ReadFile(filepath.Join(data, "icons", "hicolor", "128x128", "apps", id+".png"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.DecodeConfig(bytes.NewReader(icon))
	if err != nil || img.Width != 128 || img.Height != 128 {
		t.Fatal(img, err)
	}
	if err := os.WriteFile(path, []byte("custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := writeLauncher(data, exe); err == nil {
		t.Fatal("replaced a user-supplied launcher")
	}
	if err := writeLauncher(data, exe+"\nExec=unexpected"); err == nil {
		t.Fatal("accepted newline")
	}
}
