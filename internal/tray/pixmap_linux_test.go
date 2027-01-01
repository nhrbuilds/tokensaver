//go:build linux && !android

package tray

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"testing"

	"fyne.io/systray"
	"github.com/godbus/dbus/v5"
)

func TestStatusNotifierIconPixmap(t *testing.T) {
	// Isolate systray's process-wide state and keep the icon off the desktop.
	if os.Getenv("TOKENSAVER_TEST_PRIVATE_BUS") != "1" {
		for _, tool := range []string{"dbus-run-session", "dbus-daemon"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skip(err)
			}
		}
		cmd := exec.Command("dbus-run-session", "--", os.Args[0], "-test.run=^"+t.Name()+"$", "-test.timeout=15s")
		cmd.Env = append(os.Environ(), "TOKENSAVER_TEST_PRIVATE_BUS=1", "DBUS_SESSION_BUS_ADDRESS=")
		if out, err := cmd.CombinedOutput(); err != nil {
			if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 127 {
				t.Skipf("dbus-run-session unavailable: %s", out)
			}
			t.Fatalf("private D-Bus session: %v\n%s", err, out)
		}
		return
	}

	host, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	start, end := systray.RunWithExternalLoop(nil, nil)
	start()
	defer end()
	item := host.Object(fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid()), "/StatusNotifierItem")
	for _, sessions := range []int{0, 1} {
		data := badgeIcon(sessions)
		setIcon(data)
		var frames []systray.PX
		if err := item.StoreProperty("org.kde.StatusNotifierItem.IconPixmap", &frames); err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		w, h := img.Bounds().Dx(), img.Bounds().Dy()
		if len(frames) != 1 || frames[0].W != w || frames[0].H != h || len(frames[0].Pix) != 4*w*h {
			t.Fatalf("%d sessions: expected one %dx%d ARGB frame", sessions, w, h)
		}
		partial := false
		for y := range h {
			for x := range w {
				c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				partial = partial || (c.A > 0 && c.A < 255)
				i := 4 * (y*w + x)
				got, want := frames[0].Pix[i:i+4], []byte{c.A, c.R, c.G, c.B}
				if !bytes.Equal(got, want) {
					t.Fatalf("%d sessions: pixel (%d,%d) ARGB %x, want %x", sessions, x, y, got, want)
				}
			}
		}
		if !partial {
			t.Fatalf("%d sessions: PNG lacks partially transparent pixels", sessions)
		}
	}
}
