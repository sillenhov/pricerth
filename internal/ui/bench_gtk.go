//go:build !windows

package ui

import (
	"fmt"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func (o *overlay) tileRow(tiles []benchTile) *gtk.Box {
	row := gtk.NewBox(gtk.OrientationHorizontal, 6)
	row.SetHomogeneous(true)
	for _, t := range tiles {
		b := gtk.NewButton()
		b.AddCSSClass("slot")
		b.SetHExpand(true)
		b.SetTooltipText(t.tip)
		if t.gear && o.vm.renderPage() == "Sandbox" {
			o.dropItem = b
		}
		if t.drop != nil {
			o.bindCurrency(b, t)
		} else if t.press != nil {
			b.ConnectClicked(t.press)
		} else {
			b.SetFocusable(false)
		}
		if t.active {
			b.AddCSSClass("active")
		}
		col := gtk.NewBox(gtk.OrientationVertical, 2)
		info := col
		if t.gear {
			b.AddCSSClass("gear")
			col = gtk.NewBox(gtk.OrientationHorizontal, 14)
			info.SetVAlign(gtk.AlignCenter)
		}
		col.Append(o.iconWidget(t))
		name := wrapped(t.title, "target-button-label")
		if t.gear {
			col.Append(info)
			name.AddCSSClass("item-" + t.rarity)
		} else {
			name.SetXAlign(.5)
			name.SetJustify(gtk.JustifyCenter)
		}
		info.Append(name)
		if t.caption != "" {
			cap := wrapped(t.caption, "target-caption")
			if !t.gear {
				cap.SetXAlign(.5)
			}
			info.Append(cap)
		}
		b.SetChild(col)
		row.Append(b)
	}
	if !tiles[0].gear {
		for i := len(tiles); i < 3; i++ {
			row.Append(gtk.NewBox(gtk.OrientationVertical, 0))
		}
	}
	return row
}

func (o *overlay) bindCurrency(b *gtk.Button, t benchTile) {
	drag := gtk.NewGestureDrag()
	drag.SetPropagationPhase(gtk.PhaseCapture)
	var x, y float64
	var moved, cancel bool
	restore := func() {
		if o.dropItem != nil {
			o.dropItem.RemoveCSSClass("active")
		}
		b.SetCursorFromName("grab")
		o.cancelDrag = nil
	}
	over := func(dx, dy float64) bool {
		item := o.dropItem
		if item == nil || cancel {
			return false
		}
		px, py, ok := b.TranslateCoordinates(item, x+dx, y+dy)
		return ok && px >= 0 && py >= 0 && px < float64(item.Width()) && py < float64(item.Height())
	}
	drag.ConnectDragBegin(func(sx, sy float64) { x, y = sx, sy; moved = false; cancel = false })
	drag.ConnectDragUpdate(func(dx, dy float64) {
		if cancel || o.dropItem == nil {
			return
		}
		if !moved {
			if dx*dx+dy*dy < 36 {
				return
			}
			moved = true
			drag.SetState(gtk.EventSequenceClaimed)
			b.SetCursorFromName("grabbing")
			if pixels := o.vm.art.images[fmt.Sprint(t.size(), "/", t.icon)]; pixels != nil && pixels.pixels != nil {
				n := t.size()
				texture := gdk.NewMemoryTexture(n, n, gdk.MemoryB8G8R8A8, glib.NewBytes(pixels.pixels), uint(4*n))
				b.SetCursor(gdk.NewCursorFromTexture(texture, n/2, n/2, nil))
			}
			o.cancelDrag = func() { cancel = true; restore() }
		}
		if over(dx, dy) {
			o.dropItem.AddCSSClass("active")
		} else {
			o.dropItem.RemoveCSSClass("active")
		}
	})
	drag.ConnectDragEnd(func(dx, dy float64) {
		apply := moved && over(dx, dy)
		restore()
		if apply {
			t.drop()
		}
	})
	b.AddController(drag)
	b.SetCursorFromName("grab")
	b.ConnectClicked(func() {
		if !moved && !cancel {
			t.press()
		}
		moved = false
		cancel = false
	})
}

func (o *overlay) iconWidget(t benchTile) *gtk.Stack {
	n := t.size()
	img := gtk.NewImage()
	img.SetPixelSize(n)
	stack := gtk.NewStack()
	stack.SetSizeRequest(n, n)
	stack.SetHAlign(gtk.AlignCenter)
	fallback := label(t.initials(), "target-caption")
	fallback.SetXAlign(.5)
	stack.AddChild(fallback)
	stack.AddChild(img)
	o.vm.icon(t, func(p []byte) {
		img.SetFromPaintable(gdk.NewMemoryTexture(n, n, gdk.MemoryB8G8R8A8, glib.NewBytes(p), uint(4*n)))
		stack.SetVisibleChild(img)
	})
	return stack
}
