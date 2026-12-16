//go:build !windows

package ui

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

// pricerth_snapshot_png renders the snapshot's node with renderer and saves it
// as a PNG. gotk4 cannot do this itself: it treats GskRenderNode as a GObject.
static int pricerth_snapshot_png(uintptr_t snap_, uintptr_t renderer_, const char *path) {
	GtkSnapshot *snap = (GtkSnapshot *)snap_;
	GskRenderer *renderer = (GskRenderer *)renderer_;
	GskRenderNode *node = gtk_snapshot_to_node(snap);
	if (node == NULL) return 1;
	GdkTexture *tex = gsk_renderer_render_texture(renderer, node, NULL);
	gsk_render_node_unref(node);
	if (tex == NULL) return 2;
	int ok = gdk_texture_save_to_png(tex, path);
	g_object_unref(tex);
	return ok ? 0 : 3;
}
*/
import "C"

import (
	"fmt"
	"unsafe"

	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gsk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// snapshotToPNG renders what snap recorded with the window's renderer.
func snapshotToPNG(snap *gtk.Snapshot, renderer gsk.Rendererer, path string) error {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	rc := C.pricerth_snapshot_png(
		C.uintptr_t(coreglib.InternObject(snap).Native()),
		C.uintptr_t(coreglib.InternObject(renderer).Native()),
		cpath)
	if rc != 0 {
		return fmt.Errorf("render to %s failed (code %d)", path, int(rc))
	}
	return nil
}
