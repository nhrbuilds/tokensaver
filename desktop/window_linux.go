//go:build desktop && cgo

package main

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>

static void setTokenSaverIdentity(void) {
    g_set_prgname("tokensaver");
    gdk_set_program_class("tokensaver");
}
*/
import "C"

// GTK records the X11 class before Wails applies the Wayland program name.
// Use the launcher ID even if the executable was renamed or is an AppImage.
func prepareWindow() {
	C.setTokenSaverIdentity()
}
