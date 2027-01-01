//go:build linux && !android && desktop && cgo

package tray

/*
#cgo pkg-config: gtk+-3.0
#include <gtk/gtk.h>
#include <stdlib.h>

static int askQuit(const char *detail) {
    if (!gtk_init_check(NULL, NULL)) return -1;
    GtkWidget *box = gtk_message_dialog_new(NULL, GTK_DIALOG_MODAL,
        GTK_MESSAGE_QUESTION, GTK_BUTTONS_NONE, "%s", "Quit TokenSaver?");
    gtk_window_set_title(GTK_WINDOW(box), "Quit TokenSaver");
    gtk_window_set_icon_name(GTK_WINDOW(box), "tokensaver");
    gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(box), "%s", detail);
    gtk_dialog_add_button(GTK_DIALOG(box), "Keep Running", GTK_RESPONSE_CANCEL);
    gtk_dialog_add_button(GTK_DIALOG(box), "Quit", GTK_RESPONSE_ACCEPT);
    gtk_dialog_set_default_response(GTK_DIALOG(box), GTK_RESPONSE_CANCEL);
    gtk_window_present(GTK_WINDOW(box));
    int response = gtk_dialog_run(GTK_DIALOG(box));
    gtk_widget_destroy(box);
    while (gtk_events_pending()) gtk_main_iteration_do(FALSE);
    return response == GTK_RESPONSE_ACCEPT;
}
*/
import "C"

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"unsafe"
)

// The tray is a separate process from Wails. All GTK calls in this process
// must run on the same OS thread, including on later attempts after Cancel.
type gtkRequest struct {
	detail string
	reply  chan int
}

var gtkQueue = sync.OnceValue(func() chan gtkRequest {
	requests := make(chan gtkRequest)
	go func() {
		runtime.LockOSThread()
		for req := range requests {
			text := C.CString(req.detail)
			answer := C.askQuit(text)
			C.free(unsafe.Pointer(text))
			req.reply <- int(answer)
		}
	}()
	return requests
})

func confirmQuit(ctx context.Context, detail string) (bool, error) {
	reply := make(chan int, 1)
	select {
	case gtkQueue() <- gtkRequest{detail, reply}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	select {
	case result := <-reply:
		if result < 0 {
			return false, errors.New("GTK display unavailable")
		}
		return result == 1, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}
