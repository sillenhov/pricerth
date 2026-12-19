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
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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
	runeTargets
}

func (l *runeLayer) clear() {
	if l.area != nil {
		l.area.SetDrawFunc(nil)
		l.area = nil
	}
	if l.window != nil {
		l.window.Destroy()
		l.window = nil
	}
	l.labels = nil
	l.panel = runeshape.Panel{}
}

func (d *desktop) stopRunes() {
	if l := d.runes; l != nil {
		d.runes = nil
		l.cancel()
		l.clear()
	}
}

func (d *desktop) toggleRunes() {
	if d.runes != nil && d.runes.window != nil {
		d.watchRunes(runeshape.Dismissed)
	} else {
		d.watchRunes(runeshape.Manual)
	}
}

// Check focus without spawning hyprctl for each sample. Use the same
// bounded JSON request as hyprctl and close the connection immediately.
func runeWindow() (clientWindow, error) {
	const wait = 250 * time.Millisecond
	dir, instance := os.Getenv("XDG_RUNTIME_DIR"), os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	if dir == "" || instance == "" {
		return activeWindow(wait)
	}
	var w clientWindow
	path := filepath.Join(dir, "hypr", instance, ".socket.sock")
	conn, err := net.DialTimeout("unix", path, wait)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return activeWindow(wait)
		}
		return w, err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(wait)); err != nil {
		return w, err
	}
	if _, err = io.WriteString(conn, "j/activewindow"); err != nil {
		return w, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 1<<20)).Decode(&w)
	return w, err
}

// grim's raw P6 output needs only the green channel. Reuse the same
// allocation for the capture and grayscale pixels. Never retain the frame.
func runePixels(data []byte, size image.Point) (*image.Gray, error) {
	header := fmt.Sprintf("P6\n%d %d\n255\n", size.X, size.Y)
	pix, ok := bytes.CutPrefix(data, []byte(header))
	if !ok || size.X < 1 || size.Y < 1 || len(pix) != size.X*size.Y*3 {
		return nil, fmt.Errorf("unexpected Runeshape capture dimensions")
	}
	for i := range len(pix) / 3 {
		pix[i] = pix[3*i+1]
	}
	return &image.Gray{Pix: pix[:len(pix)/3], Stride: size.X, Rect: image.Rectangle{Max: size}}, nil
}

func foregroundRunes() runeshape.Game {
	game, err := runeWindow()
	if err != nil || game.Address == "" || !gameFocused(game.Class, game.Title) {
		return runeshape.Game{}
	}
	origin := image.Pt(game.At[0], game.At[1])
	bounds := image.Rect(0, 0, game.Size[0], game.Size[1]).Add(origin)
	// Grabs are sequential and inspect copies only the strips it needs.
	// Reuse the backing buffer while this panel is being tracked.
	var data bytes.Buffer
	grab := func(ctx context.Context, area image.Rectangle) (image.Image, error) {
		current, err := runeWindow()
		if err != nil || current.Address != game.Address || current.At != game.At || current.Size != game.Size {
			return nil, err
		}
		crop := area.Add(origin)
		geometry := fmt.Sprintf("%d,%d %dx%d", crop.Min.X, crop.Min.Y, crop.Dx(), crop.Dy())
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		data.Reset()
		data.Grow(crop.Dx()*crop.Dy()*3 + 1024)
		cmd := exec.CommandContext(ctx, "grim", "-g", geometry, "-s", "1", "-t", "ppm", "-")
		cmd.Stdout = &data
		if err := cmd.Run(); err != nil {
			return nil, err
		}
		return runePixels(data.Bytes(), crop.Size())
	}
	return runeshape.Game{Bounds: bounds, Grab: grab}
}

func (d *desktop) watchRunes(mode runeshape.Mode) {
	d.stopRunes()
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") == "" {
		return
	}
	if _, err := exec.LookPath("grim"); err != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	requests := make(chan runeshape.Request, 1)
	l := &runeLayer{cancel: cancel, runeTargets: runeTargets{requests: requests}}
	d.runes = l
	go runeshape.Watch(ctx, mode, foregroundRunes, requests, func(panel runeshape.Panel, labels []runeshape.Label) {
		glib.IdleAdd(func() {
			if d.runes != l {
				return
			}
			column := runeColumn(panel)
			if column.Empty() {
				l.clear()
				return
			}
			if l.window == nil && !l.init(panel, column) {
				d.stopRunes()
				return
			}
			l.panel, l.labels = panel, labels
			l.area.QueueDraw()
		})
	})
}

// Read the shortcut description from the sample Hyprland binding. Custom
// bindings without that description keep a generic price-key hint.
func runeShortcut() string {
	h := newHyprland(false)
	if h == nil {
		return "Price key"
	}
	out, err := h.run("-j", "binds")
	var binds []struct {
		Description, Key string
		Modmask          int
	}
	if err == nil && json.Unmarshal([]byte(out), &binds) == nil {
		for _, b := range binds {
			if b.Description == "pricerth: price check hovered item" && b.Modmask == 64 && b.Key != "" {
				return "Super+" + b.Key
			}
		}
	}
	return "Price key"
}

func (l *runeLayer) init(panel runeshape.Panel, column image.Rectangle) bool {
	if l.key == "" {
		l.key = runeShortcut()
	}
	s := panel.Scale
	l.window = gtk.NewWindow()
	l.window.SetDecorated(false)
	l.window.AddCSSClass("rune-layer")
	if C.runes_layer(C.uintptr_t(coreglib.InternObject(l.window).Native()), C.int(column.Min.X), C.int(column.Min.Y)) == 0 {
		return false
	}
	l.area = gtk.NewDrawingArea()
	l.area.SetContentWidth(column.Dx())
	l.area.SetContentHeight(column.Dy())
	l.area.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, _, _ int) {
		scale := float64(panel.Height) / 1385
		cr.SelectFontFace("Noto Sans", cairo.FontSlantNormal, cairo.FontWeightBold)
		width := float64(column.Dx()) - 6*scale
		drawBadge(cr, scale, 3*scale, 20*scale, width, l.title(), false)
		for _, label := range l.labels {
			drawBadge(cr, scale, 3*scale, float64(label.Y-s(138)), width, l.text(label), label.Best)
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
