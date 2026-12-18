//go:build !windows

package ui

import (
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
		if t.press != nil {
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
		n := t.size()
		img := gtk.NewImage()
		img.SetPixelSize(n)
		img.SetVisible(false)
		o.vm.icon(t, func(p []byte) {
			img.SetFromPaintable(gdk.NewMemoryTexture(n, n, gdk.MemoryB8G8R8A8, glib.NewBytes(p), uint(4*n)))
			img.SetVisible(true)
		})
		col.Append(img)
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
