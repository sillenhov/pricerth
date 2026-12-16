//go:build !windows

package ui

import (
	"fmt"
	"math"
	"time"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/graphene"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"pricerth/internal/price"
)

// The hover tooltips (a listing's comparison, a craft step's details) open
// in a popover of their own beside the window, never over the list (GTK's
// own tooltip opens under the pointer, over the rows below the hovered one).
// Where: placeTip.

// tipDelay is how long the pointer rests on a row before its tooltip opens;
// moving on to another row within tipBrowse opens the next one at once.
const (
	tipDelay  = 500 * time.Millisecond
	tipBrowse = 300 * time.Millisecond
	// tipKeepFor is how long after a render its hovered row may still get
	// its tooltip back without the delay (keptDelay).
	tipKeepFor = time.Second
)

// hoverTip opens build's content beside the window while the pointer rests
// on row. build runs on the first hover; nil means no tooltip. key names
// the row across renders (listingTipKey, stepTipKey): the row a render
// replaces keeps its tooltip when it is still under the pointer.
func (o *overlay) hoverTip(row *gtk.Box, key string, build func() gtk.Widgetter) {
	var content gtk.Widgetter
	built := false
	open := func() {
		if !built {
			built = true
			content = build()
		}
		if content != nil {
			o.showTip(row, content)
		}
	}
	// start opens the tooltip after delay, unless another hover, a leave,
	// a render or close comes first.
	start := func(delay time.Duration) {
		gen := o.beginHover(key, row)
		if delay <= 0 {
			open()
			return
		}
		glib.TimeoutAdd(uint(delay/time.Millisecond), func() bool {
			if o.tipDue(gen) && o.tipParent != nil {
				open()
			}
			return false
		})
	}
	motion := gtk.NewEventControllerMotion()
	motion.ConnectEnter(func(x, y float64) {
		if o.tipRow == row { // a render kept it: already open or due
			return
		}
		delay, kept := o.keptDelay(key)
		if !kept {
			o.tipSince = o.now()
			delay = tipDelay
			if o.now().Sub(o.tipHidden) < tipBrowse {
				delay = 0
			}
		}
		start(delay)
	})
	motion.ConnectLeave(func() {
		if o.tipRow == row { // not a row an earlier render dropped
			o.leaveTip()
		}
	})
	row.AddController(motion)
	if key != "" && key == o.tipWant {
		o.keepTipAcross(row, key, start)
	}
}

// keepTipAcross gives row, the one hovered before this render, the tooltip
// it had once it is laid out, when it is still under the pointer (a render
// that moved it away, or another row into its place, closes the tooltip):
// GTK sends no enter to a new row under a still pointer. Should GTK send
// one first, the enter handler does the same (keptDelay).
func (o *overlay) keepTipAcross(row *gtk.Box, key string, start func(time.Duration)) {
	gen := o.tipGen
	row.AddTickCallback(func(gtk.Widgetter, gdk.FrameClocker) bool {
		if gen != o.tipGen || o.closed.Load() { // a hover, leave, render or close came first
			return false
		}
		if row.Width() == 0 {
			return true // not laid out yet: the next frame
		}
		b, ok := row.ComputeBounds(o.window)
		if !ok || !o.ptrIn || !keepTip(key, key, boundsBox(b), int(math.Floor(o.ptrX)), int(math.Floor(o.ptrY))) {
			o.tipWant = ""
			return false
		}
		if delay, kept := o.keptDelay(key); kept {
			start(delay)
		}
		return false
	})
}

// keptDelay is the delay of the row hovered before this render (key): none
// when its tooltip was open, else what was left of tipDelay. kept is false
// for any other row. It is used at most once, and forgotten when another
// hover starts, on a leave of a row or of the window, and tipKeepFor after
// the render.
func (o *overlay) keptDelay(key string) (delay time.Duration, kept bool) {
	if o.tipWant != "" && o.now().Sub(o.tipWantAt) >= tipKeepFor {
		o.forgetKept()
	}
	if key == "" || key != o.tipWant {
		return 0, false
	}
	o.tipWant = ""
	if o.tipWasOpen {
		return 0, true
	}
	return max(tipDelay-o.now().Sub(o.tipSince), 0), true
}

// pointerMoved follows the pointer over the window (window coordinates)
// and closes a tooltip whose row it left without the row seeing it (a row
// that got its tooltip from a render).
func (o *overlay) pointerMoved(x, y float64) {
	o.ptrX, o.ptrY, o.ptrIn = x, y, true
	if o.tipRow == nil {
		return
	}
	b, ok := o.tipRow.ComputeBounds(o.window)
	if !ok || !keepTip(o.tipKey, o.tipKey, boundsBox(b), int(math.Floor(x)), int(math.Floor(y))) {
		o.leaveTip()
	}
}

// pointerLeft: the pointer left the window.
func (o *overlay) pointerLeft() {
	o.ptrIn = false
	o.forgetKept()
	if o.tipRow != nil {
		o.leaveTip()
	}
}

// leaveTip ends the hover: a pending open is cancelled, an open tooltip
// closes (moving on to the next row within tipBrowse opens its at once).
func (o *overlay) leaveTip() {
	o.armTip()
	if o.tip != nil {
		o.tipHidden = o.now()
	}
	o.hideTip()
	o.tipKey, o.tipRow = "", nil
	o.forgetKept()
}

// forgetTip is a render's start: the tooltip closes and a pending one is
// cancelled; the row hovered (its key, and whether its tooltip was open) is
// kept for the new rows (hoverTip).
func (o *overlay) forgetTip() {
	o.forgetKept()
	if o.tipRow != nil {
		o.tipWant, o.tipWasOpen, o.tipWantAt = o.tipKey, o.tip != nil, o.now()
	}
	o.hideTip()
	o.armTip()
	o.tipKey, o.tipRow = "", nil
}

// boundsBox is a widget's bounds in window coordinates as a rowBox.
func boundsBox(b *graphene.Rect) rowBox {
	return rowBox{Left: int(b.X()), Right: int(b.X() + b.Width()), Top: int(b.Y()), H: int(b.Height())}
}

// now is the hover tooltips' clock.
func (o *overlay) now() time.Time {
	if o.clock != nil {
		return o.clock()
	}
	return time.Now()
}

// beginHover makes row (named key) the hovered row, its tooltip due; a
// pending open of an earlier hover no longer opens. It returns the hover's
// generation.
func (o *overlay) beginHover(key string, row *gtk.Box) int {
	gen := o.armTip()
	o.tipKey, o.tipRow = key, row
	o.forgetKept()
	return gen
}

// forgetKept forgets the row a render kept (keptDelay).
func (o *overlay) forgetKept() { o.tipWant, o.tipWasOpen = "", false }

// armTip starts a hover: a pending open from an earlier one no longer
// opens. It returns the hover's generation.
func (o *overlay) armTip() int {
	o.tipGen++
	return o.tipGen
}

// tipDue reports whether the hover of generation gen may still open its
// tooltip: no later hover, leave or render, and the overlay is not closed.
func (o *overlay) tipDue(gen int) bool { return gen == o.tipGen && !o.closed.Load() }

// listingTipKey names a listing's row across renders: by its trade id, else
// by seller, price and when it was listed.
func listingTipKey(l price.Listing) string {
	if l.ID != "" {
		return "l:" + l.ID
	}
	return fmt.Sprintf("l:%s|%g|%s|%d", l.Seller, l.Amount, l.Currency, l.Indexed.UnixNano())
}

// stepTipKey names a craft step's row across renders: its place and text.
func stepTipKey(n int, text string) string { return fmt.Sprintf("s:%d:%s", n, text) }

// keepTip reports whether a render's row with key keeps the tooltip of the
// row hovered before it (want): the same listing or step, with the pointer
// (x, y) on it.
func keepTip(want, key string, row rowBox, x, y int) bool {
	return want != "" && key == want && x >= row.Left && x < row.Right && y >= row.Top && y < row.Top+row.H
}

// showTip opens content beside the window, level with row.
func (o *overlay) showTip(row *gtk.Box, content gtk.Widgetter) {
	o.hideTip()
	parent := o.tipParent
	// GTK points the popover at a rectangle in its parent's coordinates
	// (inside the overlay's border); the placement works in the window's.
	b, ok := row.ComputeBounds(parent)
	wb, wok := row.ComputeBounds(o.window)
	if !ok || !wok {
		return
	}
	rb := boundsBox(wb)

	pop := gtk.NewPopover()
	pop.AddCSSClass("hover-tip")
	pop.SetHasArrow(false)
	pop.SetAutohide(false) // no grab: the keys stay with the overlay
	pop.SetCanFocus(false)
	pop.SetCanTarget(false)
	pop.SetChild(content)
	pop.SetParent(parent)
	_, h, _, _ := gtk.BaseWidget(content).Measure(gtk.OrientationVertical, tooltipWidth)

	var p tipPlace
	win, haveWin, _, _, _ := o.windowState()
	if haveWin && o.place.haveArea {
		// Hyprland's position; GTK's size, which is current.
		if w, hh := o.window.Width(), o.window.Height(); w > 0 && hh > 0 {
			win.W, win.H = w, hh
		}
		p = placeTip(win, rb, tooltipWidth, h, o.place.area)
	} else {
		p = placeTipRow(rb, h)
	}
	pos := gtk.PosRight
	if p.Side == tipLeft {
		pos = gtk.PosLeft
	}
	pop.SetPosition(pos)
	r := gdk.NewRectangle(int(b.X()), int(b.Y()), max(int(b.Width()), 1), max(int(b.Height()), 1))
	pop.SetPointingTo(&r)
	pop.SetOffset(p.DX, p.DY)
	pop.Popup()
	o.tip = pop
	o.debugf("tooltip: %+v for row %+v, %d px high", p, rb, h)
}

// hideTip closes the open tooltip; its content is kept for the next hover.
func (o *overlay) hideTip() {
	if o.tip == nil {
		return
	}
	o.tip.Popdown()
	o.tip.SetChild(nil)
	o.tip.Unparent()
	o.tip = nil
}
