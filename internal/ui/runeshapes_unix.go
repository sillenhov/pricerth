//go:build !windows

package ui

/*
#cgo pkg-config: gtk4-layer-shell-0 gtk4
#include <gtk/gtk.h>
#include <gtk4-layer-shell.h>

static void passthrough(GtkWidget *w, gpointer data) {
 GdkSurface *surface = gtk_native_get_surface(GTK_NATIVE(w));
 cairo_region_t *empty = cairo_region_create();
 gdk_surface_set_input_region(surface, empty);
 cairo_region_destroy(empty);
}

// Use compositor coordinates, including when a panel reserves screen space.
static int runes_layer(uintptr_t native, int x, int y) {
 GtkWindow *w = (GtkWindow *)native;
 if (!gtk_layer_is_supported()) return 0;
 GListModel *monitors = gdk_display_get_monitors(gtk_widget_get_display(GTK_WIDGET(w)));
 for (guint i = 0; i < g_list_model_get_n_items(monitors); ++i) {
  g_autoptr(GdkMonitor) m = g_list_model_get_item(monitors, i);
  GdkRectangle r;
  gdk_monitor_get_geometry(m, &r);
  if (x < r.x || y < r.y || x >= r.x+r.width || y >= r.y+r.height) continue;
  gtk_layer_init_for_window(w);
  gtk_layer_set_namespace(w, "pricerth-runeshapes");
  gtk_layer_set_monitor(w, m);
  gtk_layer_set_layer(w, GTK_LAYER_SHELL_LAYER_OVERLAY);
  gtk_layer_set_keyboard_mode(w, GTK_LAYER_SHELL_KEYBOARD_MODE_NONE);
  gtk_layer_set_exclusive_zone(w, -1);
  gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_TOP, TRUE);
  gtk_layer_set_anchor(w, GTK_LAYER_SHELL_EDGE_LEFT, TRUE);
  gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_LEFT, x-r.x);
  gtk_layer_set_margin(w, GTK_LAYER_SHELL_EDGE_TOP, y-r.y);
  g_signal_connect(w, "map", G_CALLBACK(passthrough), NULL);
  return 1;
 }
 return 0;
}
*/
import "C"

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"time"

	"github.com/diamondburned/gotk4/pkg/cairo"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"pricerth/internal/runeshape"
)

type runeLayer struct {
	cancel context.CancelFunc
	window *gtk.Window
	area   *gtk.DrawingArea
	labels []runeshape.Label
}

func (d *desktop) stopRunes() {
	if l := d.runes; l != nil {
		d.runes = nil
		l.cancel()
		if l.area != nil {
			l.area.SetDrawFunc(nil)
		}
		if l.window != nil {
			l.window.Destroy()
		}
	}
}

func (d *desktop) toggleRunes() {
	if d.runes != nil {
		d.stopRunes()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &runeLayer{cancel: cancel}
	d.runes = l
	go func() {
		defer glib.IdleAdd(func() {
			if d.runes == l {
				d.stopRunes()
			}
		})
		game, err := activeWindow(250 * time.Millisecond)
		if err != nil || !gameFocused(game.Class, game.Title) {
			return
		}
		h := game.Size[1]
		if h < 540 || game.Size[0] < h || game.Address == "" {
			return
		}
		crop := runeshape.Region(h).Add(image.Pt(game.At[0], game.At[1]))
		geometry := fmt.Sprintf("%d,%d %dx%d", crop.Min.X, crop.Min.Y, crop.Dx(), crop.Dy())
		grab := func(ctx context.Context) (image.Image, error) {
			current, err := activeWindow(250 * time.Millisecond)
			if err != nil || current.Address != game.Address || current.At != game.At || current.Size != game.Size {
				return nil, err
			}
			ctx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			data, err := exec.CommandContext(ctx, "grim", "-g", geometry, "-s", "1", "-l", "0", "-").Output()
			if err != nil {
				return nil, err
			}
			return png.Decode(bytes.NewReader(data))
		}
		show := func(labels []runeshape.Label) {
			glib.IdleAdd(func() {
				if d.runes != l {
					return
				}
				if l.window == nil && !l.init(game) {
					d.stopRunes()
					return
				}
				l.labels = labels
				l.area.QueueDraw()
			})
		}
		if err := runeshape.Track(ctx, h, grab, show); err != nil && ctx.Err() == nil {
			fmt.Fprintln(os.Stderr, "pricerth: Runeshape prices:", err)
		}
	}()
}

func (l *runeLayer) init(game clientWindow) bool {
	h := game.Size[1]
	s := func(i int) int { return runeshape.Scale(h, i) }
	l.window = gtk.NewWindow()
	l.window.SetDecorated(false)
	l.window.AddCSSClass("rune-layer")
	if C.runes_layer(C.uintptr_t(coreglib.InternObject(l.window).Native()), C.int(game.At[0]+s(60)), C.int(game.At[1]+s(138))) == 0 {
		return false
	}
	l.area = gtk.NewDrawingArea()
	l.area.SetContentWidth(s(264))
	l.area.SetContentHeight(s(700))
	l.area.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, _, _ int) {
		scale := float64(h) / 1385
		cr.SelectFontFace("Noto Sans", cairo.FontSlantNormal, cairo.FontWeightBold)
		drawBadge(cr, scale, 8*scale, 20*scale, 150*scale, "Stack value", false)
		for _, label := range l.labels {
			drawBadge(cr, scale, 156*scale, float64(label.Y-s(138)), 104*scale, label.Text, label.Best)
		}
	})
	l.window.SetChild(l.area)
	l.window.SetVisible(true)
	return true
}

func drawBadge(cr *cairo.Context, scale, x, y, width float64, text string, best bool) {
	fill, ink, line := runeColors(best)
	r, h := 5*scale, 16*scale
	cr.NewPath()
	cr.Arc(x+width-r, y-h+r, r, -math.Pi/2, 0)
	cr.Arc(x+width-r, y+h-r, r, 0, math.Pi/2)
	cr.Arc(x+r, y+h-r, r, math.Pi/2, math.Pi)
	cr.Arc(x+r, y-h+r, r, math.Pi, 3*math.Pi/2)
	cr.ClosePath()
	cr.SetSourceRGB(rgb01(fill))
	cr.FillPreserve()
	cr.SetSourceRGB(rgb01(line))
	cr.SetLineWidth(1.5 * scale)
	cr.Stroke()
	cr.SetSourceRGB(rgb01(ink))
	size := 19 * scale
	cr.SetFontSize(size)
	ext := cr.TextExtents(text)
	if ext.Width > width-10*scale {
		cr.SetFontSize(size * (width - 10*scale) / ext.Width)
		ext = cr.TextExtents(text)
	}
	cr.MoveTo(x+(width-ext.Width)/2-ext.XBearing, y-ext.Height/2-ext.YBearing)
	cr.ShowText(text)
}
