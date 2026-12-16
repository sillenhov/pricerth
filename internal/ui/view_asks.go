//go:build !windows

package ui

import (
	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

type (
	cairoContext = cairo.Context
	frameClocker = gdk.FrameClocker
)

// frameTime is the frame clock's time in microseconds.
func frameTime(c gdk.FrameClocker) int64 { return gdk.BaseFrameClock(c).FrameTime() }

// askWidget keeps counts and price ranges aligned, with room for labels
// to wrap at the compact window width.
func askWidget(t askTable) gtk.Widgetter {
	rows := [][3]string{{t.Heading, "Listings", "Asking prices"}}
	for _, r := range t.Rows {
		rows = append(rows, [3]string{r.Label, count(r.Count), r.Prices})
	}
	return comparisonGrid(rows)
}

func comparisonGrid(rows [][3]string) gtk.Widgetter {
	g := gtk.NewGrid()
	g.AddCSSClass("asks")
	g.SetColumnSpacing(24)
	g.SetRowSpacing(4)
	for i, row := range rows {
		for col, text := range row {
			style := "ask-heading"
			if i > 0 {
				style = []string{"ask-label", "ask-count", "ask-price"}[col]
			}
			l := wrapped(text, style)
			if col == 0 {
				l.SetHExpand(true)
			} else {
				l.SetXAlign(1)
			}
			l.SetVAlign(gtk.AlignBaseline)
			g.Attach(l, col, i, 1, 1)
		}
	}
	return g
}
