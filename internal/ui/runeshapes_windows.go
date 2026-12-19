package ui

import (
	"context"
	"fmt"
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"pricerth/internal/clipboard"
	"pricerth/internal/runeshape"
)

type runeLayer struct {
	runeTargets
	held      bool
	window    uintptr
	cancel    context.CancelFunc
	updates   chan runeUpdate
	dismissed bool
}

func (l *runeLayer) close() {
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.updates = nil
	l.clear()
}

func (l *runeLayer) clear() {
	l.panel, l.labels = runeshape.Panel{}, nil
	if l.window != 0 {
		destroyWindow.Call(l.window)
		l.window = 0
	}
}

func clientBounds(game windows.HWND) image.Rectangle {
	var area windows.Rect
	var p struct{ X, Y int32 }
	if ok, _, _ := user.NewProc("GetClientRect").Call(uintptr(game), uintptr(unsafe.Pointer(&area))); ok == 0 {
		return image.Rectangle{}
	}
	if ok, _, _ := user.NewProc("ClientToScreen").Call(uintptr(game), uintptr(unsafe.Pointer(&p))); ok == 0 {
		return image.Rectangle{}
	}
	return image.Rect(0, 0, int(area.Right), int(area.Bottom)).Add(image.Pt(int(p.X), int(p.Y)))
}

type runeUpdate struct {
	panel  runeshape.Panel
	labels []runeshape.Label
}

func foregroundRunes() runeshape.Game {
	game := windows.GetForegroundWindow()
	if !clipboard.GameWindow(game) {
		return runeshape.Game{}
	}
	bounds := clientBounds(game)
	grab := func(ctx context.Context, area image.Rectangle) (image.Image, error) {
		if ctx.Err() != nil || windows.GetForegroundWindow() != game || clientBounds(game) != bounds {
			return nil, nil
		}
		return grabRunes(area.Add(bounds.Min))
	}
	return runeshape.Game{Bounds: bounds, Grab: grab}
}

// PollRuneshapes runs on the listener's GUI thread. Ignore auto-repeat,
// Ctrl+Shift+F price checks and the player's configured price shortcut.
func (set *WindowSet) PollRuneshapes(parent context.Context, enabled, allowToggle bool) {
	l := &set.runes
	if !enabled {
		l.close()
		return
	}
	down := allowToggle && clipboard.KeyDown('F')
	trigger := down && !l.held && clipboard.KeyDown(0x11) && !clipboard.KeyDown(0x10) && !clipboard.KeyDown(0x12) && !clipboard.KeyDown(0x5B) && !clipboard.KeyDown(0x5C)
	l.held = down
	mode := runeshape.Automatic
	if trigger && clipboard.GameWindow(windows.GetForegroundWindow()) {
		mode = runeshape.Manual
		if l.window != 0 {
			mode = runeshape.Dismissed
		}
		l.close()
	}
	if l.cancel == nil {
		if l.dismissed {
			mode = runeshape.Dismissed
			l.dismissed = false
		}
		ctx, cancel := context.WithCancel(parent)
		updates := make(chan runeUpdate, 1)
		l.cancel, l.updates = cancel, updates
		requests := make(chan runeshape.Request, 1)
		l.requests = requests
		go runeshape.Watch(ctx, mode, foregroundRunes, requests, func(panel runeshape.Panel, labels []runeshape.Label) {
			select {
			case updates <- runeUpdate{panel, labels}:
			case <-ctx.Done():
			}
		})
	}
	select {
	case u := <-l.updates:
		if u.panel.Height == 0 || !clipboard.GameWindow(windows.GetForegroundWindow()) {
			l.clear()
			return
		}
		if set.PriceShortcut != nil {
			l.key, _ = set.PriceShortcut()
		}
		l.panel, l.labels = u.panel, u.labels
		if !l.paint(u.panel, u.labels) {
			l.clear()
		}
	default:
	}
}

// CheckRuneGem handles the normal shortcut when the pointer is over a gem.
func (set *WindowSet) CheckRuneGem(check func(context.Context, string, func(Check))) bool {
	if len(set.runes.labels) == 0 || !clipboard.GameWindow(windows.GetForegroundWindow()) {
		return false
	}
	x, y := cursor()
	return set.runes.checkAt(x, y, check)
}

// Screen DCs must be released by the thread that obtained them.
func runeBitmap(w, h int, paint func(screen, dc, bmp, old uintptr) bool) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := user.NewProc("GetDC").Call(0)
	if screen == 0 {
		return false
	}
	defer user.NewProc("ReleaseDC").Call(0, screen)
	dc, _, _ := createDC.Call(screen)
	if dc == 0 {
		return false
	}
	defer deleteDC.Call(dc)
	bmp, _, _ := createBitmap.Call(screen, uintptr(w), uintptr(h))
	if bmp == 0 {
		return false
	}
	defer deleteObject.Call(bmp)
	old, _, _ := selectObject.Call(dc, bmp)
	defer selectObject.Call(dc, old)
	return paint(screen, dc, bmp, old)
}

func grabRunes(crop image.Rectangle) (image.Image, error) {
	w, h := crop.Dx(), crop.Dy()
	// Only the green channel is sampled, in the same position in BGRA and RGBA.
	pixels := image.NewRGBA(image.Rect(0, 0, w, h))
	ok := runeBitmap(w, h, func(screen, dc, bmp, old uintptr) bool {
		copied, _, _ := bitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), screen, uintptr(crop.Min.X), uintptr(crop.Min.Y), 0xcc0020)
		if copied == 0 {
			return false
		}
		selectObject.Call(dc, old)
		header := [10]uint32{40, uint32(w), uint32(-h), 1 | 32<<16}
		rows, _, _ := gdi.NewProc("GetDIBits").Call(dc, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pixels.Pix[0])), uintptr(unsafe.Pointer(&header[0])), 0)
		return int(rows) == h
	})
	if !ok {
		return nil, fmt.Errorf("could not read the Runeshape panel")
	}
	return pixels, nil
}

func (l *runeLayer) paint(panel runeshape.Panel, labels []runeshape.Label) bool {
	s := panel.Scale
	column := runeColumn(panel)
	if column.Empty() {
		return false
	}
	w, h := column.Dx(), column.Dy()
	if l.window == 0 {
		// WS_EX_NOACTIVATE | LAYERED | TOOLWINDOW | TRANSPARENT | TOPMOST.
		l.window, _, _ = createWindow.Call(0x080800A8, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, 0)
		if l.window == 0 {
			return false
		}
	}
	var fonts nativeWindow
	fonts.fonts[faceBold], _, _ = createFont.Call(uintptr(-s(21)), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Segoe UI"))))
	defer fonts.closeFonts()
	ok := runeBitmap(w, h, func(screen, dc, bmp, old uintptr) bool {
		transparent.Call(dc, 1)
		brush, _, _ := getStock.Call(18)
		c := canvas{w: &fonts, dc: dc, brush: brush}
		c.fill(rect{0, 0, w, h}, "#000000")
		badge := func(box rect, text string, best bool) {
			fill, ink, line := runeColors(best)
			c.fill(box, line)
			box.X++
			box.Y++
			box.W -= 2
			box.H -= 2
			c.fill(box, fill)
			c.text(box, text, faceBold, ink, singleLine|alignCenter)
		}
		badge(rect{s(3), s(4), w - 2*s(3), s(32)}, l.title(), false)
		for _, label := range labels {
			badge(rect{s(3), label.Y - s(154), w - 2*s(3), s(32)}, l.text(label), label.Best)
		}
		to := [2]int32{int32(column.Min.X), int32(column.Min.Y)}
		size := [2]int32{int32(w), int32(h)}
		var from [2]int32
		// ULW_COLORKEY removes the black background between badges.
		result, _, _ := user.NewProc("UpdateLayeredWindow").Call(l.window, screen, uintptr(unsafe.Pointer(&to)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&from)), 0, 0, 1)
		return result != 0
	})
	if ok {
		user.NewProc("ShowWindow").Call(l.window, 4)
	} // SW_SHOWNOACTIVATE
	return ok
}
