//go:build !windows

package ui

import (
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// tipFrame holds tooltip content at exactly tooltipWidth with its 1 px Seam
// outline for both the hover popover and screenshots.
func tipFrame(content *gtk.Box) *gtk.ScrolledWindow {
	content.AddCSSClass("tip-inline")
	return clampWidth(content, tooltipWidth)
}

// tooltipWidget renders a tipView (spec §7.2): name and price, the listing's
// facts, its match, then the yours/theirs table.
func tooltipWidget(v tipView) *gtk.Box {
	root := gtk.NewBox(gtk.OrientationVertical, 2)
	root.AddCSSClass("tip")

	head := gtk.NewBox(gtk.OrientationHorizontal, 12)
	title := wrapped(v.Title, "tip-title", v.RarityClass)
	title.SetHExpand(true)
	title.SetVAlign(gtk.AlignBaseline)
	head.Append(title)
	if v.Price != "" {
		p := label(v.Price, "tip-price")
		p.SetVAlign(gtk.AlignBaseline)
		head.Append(p)
	}
	root.Append(head)
	if v.Info != "" {
		info := wrapped(v.Info, "tip-info")
		root.Append(info)
	}
	if v.Match != "" {
		root.Append(label(v.Match, "tip-info"))
	}
	if len(v.totals) > 0 {
		root.Append(totalTable(v.totals[:min(len(v.totals), 8)]))
		root.Append(wrapped("Click to compare all totals and modifiers", "tip-colhead"))
		if v.Reason == "" {
			return root
		}
	}
	if v.Reason != "" {
		root.Append(wrapped(v.Reason, "tip-reason"))
		return root
	}

	if len(v.Rows) > 0 {
		g := gtk.NewGrid()
		g.AddCSSClass("tip-table")
		g.SetColumnSpacing(0)
		g.SetRowSpacing(4)
		compared := v.Match != ""
		line := 0
		if compared {
			for col, text := range map[int]string{1: "yours", 2: "theirs"} {
				h := label(text, "tip-colhead")
				h.SetXAlign(1)
				h.SetMarginStart(tipValueGapPx)
				g.Attach(h, col, 0, 1, 1)
			}
			line = 1
		} else {
			h := label("theirs", "tip-colhead")
			h.SetXAlign(1)
			h.SetMarginStart(tipValueGapPx)
			g.Attach(h, 2, 0, 1, 1)
			line = 1
		}
		rows := append(v.Rows[:len(v.Rows):len(v.Rows)], v.Slots...)
		for _, r := range rows {
			tipRowWidgets(g, line, r)
			line++
		}
		root.Append(g)
	}
	if v.Note != "" {
		root.Append(wrapped(v.Note, "tip-note"))
	}
	return root
}

// Reserve half the tooltip for stat names even when both rolls wrap.
const tipLabelMinPx = tooltipWidth * 50 / 100

// Gaps in the table: after the label column, and before each value column.
const (
	tipLabelGapPx = 12
	tipValueGapPx = 14
)

// Keep "key" and "ignored" beside the label so long rolls get two columns.
// A tag uses a non-breaking space so
// it follows the last word. Its natural width is kept small (max-width-chars)
// so the grid gives the values their natural widths first and the rest to
// the label column, which never gets under tipLabelMinPx.
func tipRowWidgets(g *gtk.Grid, line int, r tipRow) {
	l := gtk.NewLabel("")
	markup := glib.MarkupEscapeText(r.Label)
	if r.Key {
		markup += "\u00a0\u00a0" + `<span foreground="` + colBrass + `" weight="600">key</span>`
	}
	if r.Ignored {
		markup += "\u00a0\u00a0" + `<span foreground="` + colAsh + `">ignored</span>`
	}
	l.SetMarkup(markup)
	l.AddCSSClass("tip-label") // Bone, an ignored one too
	l.SetXAlign(0)
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapWordChar)
	l.SetMaxWidthChars(1)
	l.SetHExpand(true)
	l.SetVAlign(gtk.AlignBaseline)
	l.SetSizeRequest(tipLabelMinPx, -1)
	l.SetMarginEnd(tipLabelGapPx)
	g.Attach(l, 0, line, 1, 1)
	value := func(text, class string) *gtk.Label {
		v := label(text, class)
		v.SetXAlign(1)
		v.SetVAlign(gtk.AlignBaseline)
		v.SetWrap(true)
		v.SetWrapMode(pango.WrapWordChar)
		v.SetMaxWidthChars(10)
		v.SetMarginStart(tipValueGapPx)
		return v
	}
	g.Attach(value(r.Yours, "tip-yours"), 1, line, 1, 1)
	theirs := value(r.Theirs, "tip-theirs")
	if r.Class != "" && !r.Ignored {
		theirs.AddCSSClass(r.Class)
	}
	g.Attach(theirs, 2, line, 1, 1)
}

func totalTable(rows []totalLine) *gtk.Grid {
	grid := gtk.NewGrid()
	grid.SetColumnSpacing(10)
	grid.SetRowSpacing(5)
	grid.SetHExpand(true)
	for i, r := range rows {
		for j, v := range r.cells {
			class := "tip-label"
			if i == 0 {
				class = "tip-colhead"
			} else if j == 3 {
				class = "tip-theirs"
			}
			w := wrapped(v, class)
			if i > 0 && j == 3 && r.tint != "" {
				w.AddCSSClass(r.tint)
			}
			if j == 0 {
				w.SetHExpand(true)
			} else {
				w.SetXAlign(1)
				w.SetWrap(false)
			}
			grid.Attach(w, j, i, 1, 1)
		}
	}
	return grid
}
