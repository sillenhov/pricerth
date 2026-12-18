//go:build !windows

package ui

import (
	"math"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// GTK builders for the panels below the actions (overlay spec §7). One panel
// is open at a time; each has a builder, so the Crafts panel
// slots in beside Listings and Details.

// textPanelMaxPx is the height above which the Details and Crafts panels
// scroll: their text is read top to bottom, so they show more at once.
const textPanelMaxPx = 520

// Reserve both screen margins and the panel's vertical padding. On a
// short display scroll the evidence while keeping the answer and keys visible.
func panelHeight(p placement, header int) int {
	const panelPadding = 8 + 12
	if !p.haveArea {
		return textPanelMaxPx
	}
	return max(3*listingLinePx, min(textPanelMaxPx, p.area.H-2*screenMargin-header-panelPadding))
}

func (o *overlay) panelWidget(limit int) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	box.AddCSSClass("panel")
	switch o.vm.Panel {
	case panelListings:
		box.Append(o.listingsPanel(limit))
	case panelCrafts:
		box.Append(o.craftsPanel(limit))
	case panelDetails:
		box.Append(o.detailsPanel(limit))
	case panelTargets:
		box.Append(o.targetsPanel(limit))
	case panelFilters:
		box.Append(o.filtersPanel(limit))
	}
	return box
}

// scrolled caps child at maxPx; it scrolls beyond.
func scrolled(child gtk.Widgetter, maxPx int) *gtk.ScrolledWindow {
	sw := gtk.NewScrolledWindow()
	sw.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	sw.SetPropagateNaturalHeight(true)
	sw.SetMaxContentHeight(maxPx)
	sw.SetChild(child)
	return sw
}

// keepScroll makes the open panel's scrolled window keep its position
// across renders (spec §7): it scrolls to the stored position once its
// content is laid out, and stores every position the reader scrolls to.
// Only the latest render's window stores (an old one being torn down may
// report 0).
func (o *overlay) keepScroll(sw *gtk.ScrolledWindow) {
	if o.vm.desk.open && o.deskScroll != nil {
		o.restoreScroll(sw, &o.deskScroll[0])
		return
	}
	o.restoreScroll(sw, &o.scrollValue)
}
func (o *overlay) restoreScroll(sw *gtk.ScrolledWindow, position *float64) {
	adj := sw.VAdjustment()
	gen := o.scrollGen
	r := newScrollRestore(*position)
	adj.ConnectChanged(func() {
		if gen == o.scrollGen {
			r.changed(func(v float64) float64 {
				adj.SetValue(v) // clamped by GTK while the content is shorter
				return adj.Value()
			})
		}
	})
	adj.ConnectValueChanged(func() {
		if gen == o.scrollGen && r.valueChanged() {
			*position = adj.Value()
		}
	})
}

// scrollRestore is keepScroll's bookkeeping, without GTK: while the stored
// position is being restored (the content still growing, so GTK clamps it),
// no position is stored; once it is reached, or the reader scrolls, every
// position is.
type scrollRestore struct {
	want      float64
	restoring bool
	setting   bool
}

func newScrollRestore(want float64) *scrollRestore {
	return &scrollRestore{want: want, restoring: want > 0}
}

// changed is the content's size changing: while restoring, it scrolls to the
// stored position with set, which returns the position GTK allowed.
func (r *scrollRestore) changed(set func(float64) float64) {
	if !r.restoring {
		return
	}
	r.setting = true
	got := set(r.want)
	r.setting = false
	if got >= r.want-0.5 {
		r.restoring = false
	}
}

// valueChanged is the position changing; it reports whether to store it:
// not for restore's own (possibly clamped) scrolling; a change by anything
// else (the reader) ends the restore.
func (r *scrollRestore) valueChanged() bool {
	if r.setting {
		return false
	}
	r.restoring = false
	return true
}

// ---- Listings ----

func (o *overlay) listingsPanel(limit int) gtk.Widgetter {
	vm := o.vm
	entries, bulk := vm.panelListings()
	lines := vm.listingLines(time.Now())
	stuck := false
	for _, l := range lines {
		stuck = stuck || l.Row.Stuck
	}
	list := gtk.NewBox(gtk.OrientationVertical, 0)
	nth := 0
	for _, l := range lines {
		if l.Heading != "" {
			list.Append(listingHeading(l))
			continue
		}
		row := listingRowWidget(l.Row, stuck)
		if l.Row.HasItem {
			e := entries[l.Row.Entry]
			click := gtk.NewGestureClick()
			click.SetButton(1)
			click.ConnectReleased(func(n int, x, y float64) {
				if n == 1 {
					vm.inspectListing(e)
				}
			})
			row.AddController(click)
			row.SetCursorFromName("pointer")
			// Built on the first hover and reused while this content is
			// shown (a render replaces it when the content changes).
			o.hoverTip(row, listingTipKey(e), func() gtk.Widgetter {
				if v := tooltipFor(vm.cmp, e, vm.mine(), vm.Unit, vm.rates(), time.Now()); v.OK {
					box := tooltipWidget(v)
					if e.Item != nil {
						box.Prepend(o.iconWidget(benchTile{icon: e.Item.BaseType, title: e.Item.BaseType}))
					}
					return tipFrame(box)
				}
				return nil
			})
		}
		if nth++; nth == o.opts.DemoTooltip { // as rowByNumber counts
			o.demoRow = row
		}
		list.Append(row)
	}
	header := listingHeader(lines, bulk, stuck)
	_, h, _, _ := header.Measure(gtk.OrientationVertical, overlayWideWidth-2)
	visible := max(2, min(maxVisibleLines, (limit-h-2)/listingLinePx))
	scrolls := len(lines) > visible
	if scrolls {
		visible-- // reserve a full row for the hint
	}
	sw := scrolled(list, visible*listingLinePx)
	o.keepScroll(sw)
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.Append(header)
	if scrolls {
		adj := sw.VAdjustment()
		box.Append(o.withFold(sw, func() string {
			return moreBelowText(moreBelow(lines, topLine(adj.Value()), visible))
		}))
	} else {
		box.Append(sw)
	}
	return box
}

// The column labels stay visible as the listings scroll.
func listingHeader(lines []listingLine, bulk, stuck bool) *gtk.Box {
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.AddCSSClass("listing-header")
	hasMatch, hasAge, hasItem := false, false, false
	for _, l := range lines {
		hasMatch = hasMatch || l.Row.Match != ""
		hasAge = hasAge || l.Row.Age != ""
		hasItem = hasItem || l.Row.HasItem
	}
	add := func(text string, width int) {
		l := label(text)
		if width > 0 {
			l.SetXAlign(1)
			l.SetSizeRequest(width, -1)
		} else {
			l.SetHExpand(true)
		}
		row.Append(l)
	}
	add("Ask", colPrice)
	add("", colUnit+5)
	gap := ""
	switch {
	case bulk:
		gap = "Stock"
	case hasMatch:
		gap = "Difference from yours"
	case hasItem:
		gap = "Hover for item details"
	}
	add(gap, 0)
	if hasMatch {
		add("Match", colMatch)
	} else {
		add("", colMatch)
	}
	if hasAge {
		add("Age", colAge)
	} else {
		add("", colAge)
	}
	if stuck {
		add("", colUnsold)
	}
	return row
}

// Keep the hint outside the viewport so it never covers the last line.
// Reserve its space until all the content fits, even at the bottom.
func (o *overlay) withFold(sw *gtk.ScrolledWindow, text func() string) *gtk.Box {
	panel := gtk.NewBox(gtk.OrientationVertical, 0)
	panel.Append(sw)
	fold := label("", "more-below", "fold")
	panel.Append(fold)
	scroll := gtk.NewEventControllerScroll(gtk.EventControllerScrollVertical | gtk.EventControllerScrollDiscrete)
	adj := sw.VAdjustment()
	scroll.ConnectScroll(func(_, dy float64) bool {
		adj.SetValue(adj.Value() + dy*math.Pow(adj.PageSize(), 2.0/3.0))
		return true
	})
	fold.AddController(scroll)

	pending := false
	update := func() {
		pending = false
		t := text()
		fold.SetText(t)
		fold.SetVisible(adj.Upper() > adj.PageSize()+0.5)
	}
	schedule := func() {
		if !pending {
			pending = true
			glib.IdleAdd(update)
		}
	}
	adj.ConnectChanged(schedule)
	adj.ConnectValueChanged(schedule)
	o.afterLayout = append(o.afterLayout, update)
	update()
	return panel
}

func listingHeading(l listingLine) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.AddCSSClass("lhead")
	h := label(l.Heading, "group-heading")
	h.SetHExpand(true)
	h.SetVAlign(gtk.AlignCenter)
	row.Append(h)
	c := label(count(l.Count), "group-heading")
	c.SetVAlign(gtk.AlignCenter)
	row.Append(c)
	return row
}

// Listing columns (spec §7.1), px.
const (
	colPrice  = 64
	colUnit   = 55
	colMatch  = 44
	colAge    = 58
	colUnsold = 54
)

func listingRowWidget(r listingRowView, stuckColumn bool) *gtk.Box {
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.AddCSSClass("lrow")
	if r.LeftOut {
		row.AddCSSClass("left-out")
	}
	bar := gtk.NewBox(gtk.OrientationHorizontal, 0)
	bar.AddCSSClass("sets-bar")
	if r.Sets {
		bar.AddCSSClass("on")
	}
	row.Append(bar)

	cell := func(text string, width int, xalign float32, classes ...string) *gtk.Label {
		l := label(text, classes...)
		l.SetXAlign(xalign)
		l.SetVAlign(gtk.AlignCenter)
		if width > 0 {
			l.SetSizeRequest(width, -1)
		}
		return l
	}
	price := cell(r.Price, colPrice, 1, "l-price")
	row.Append(price)
	unit := cell(r.Unit, colUnit, 0, "l-unit")
	unit.SetMarginStart(5)
	row.Append(unit)
	gap := cell(r.Gap, 0, 0, "l-gap")
	gap.SetHExpand(true)
	gap.SetEllipsize(pango.EllipsizeEnd)
	row.Append(gap)
	row.Append(cell(r.Match, colMatch, 1, "l-match"))
	age := cell(r.Age, colAge, 1, "l-age")
	if r.Stuck {
		age.AddCSSClass("stuck")
	}
	row.Append(age)
	if stuckColumn {
		word := ""
		if r.Stuck {
			word = "unsold"
		}
		u := cell(word, colUnsold, 1, "l-unsold")
		row.Append(u)
	}
	return row
}

// ---- Details ----

func (o *overlay) detailsPanel(limit int) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("details")
	for i, sec := range o.vm.details() {
		h := label(sec.Heading, "detail-heading")
		if i == 0 {
			h.SetMarginTop(0)
		}
		box.Append(h)
		switch {
		case len(sec.Drivers) > 0:
			box.Append(driverGrid(sec.Drivers))
			if sec.Note != "" {
				n := wrapped(sec.Note, "tip-note") // the tooltip's note: Ash 12
				n.SetMarginStart(indentPx)
				box.Append(n)
			}
			continue
		case sec.Heading == headingGuide || sec.Heading == headingHistory:
			g := gtk.NewGrid()
			g.SetColumnSpacing(12)
			g.SetRowSpacing(4)
			g.SetMarginStart(indentPx)
			for i, l := range sec.Lines {
				name := wrapped(l.Cells[0], "detail-text")
				name.SetHExpand(true)
				amt := wrapped(l.Cells[1], "ask-price")
				amt.SetXAlign(1)
				g.Attach(name, 0, i, 1, 1)
				g.Attach(amt, 1, i, 1, 1)
			}
			box.Append(g)
			note := wrapped(sec.Note, "tip-note")
			note.SetMarginStart(indentPx)
			box.Append(note)
			continue
		case sec.Heading == headingSources:
			box.Append(sourceGrid(sec.Lines))
			continue
		}
		for _, l := range sec.Lines {
			t := wrapped(strings.Join(l.Cells, "  "), "detail-text")
			t.SetMarginStart(indentPx)
			box.Append(t)
		}
	}
	sw := scrolled(box, limit-foldPx)
	o.keepScroll(sw)
	adj := sw.VAdjustment()
	return o.withFold(sw, func() string { return detailsFoldText(adj.Value(), adj.PageSize(), adj.Upper()) })
}

// Driver bars: a column of driverMaxPx after the amounts; 4 px high.
const driverBarH = 4

// driverGrid lays out "What buyers pay for" (spec §7.4): label (with "key"),
// amount right-aligned, then the bar or "ignored".
func driverGrid(lines []driverLine) gtk.Widgetter {
	g := gtk.NewGrid()
	g.SetColumnSpacing(12)
	g.SetRowSpacing(3)
	g.SetMarginStart(indentPx)
	for i, d := range lines {
		name := gtk.NewBox(gtk.OrientationHorizontal, 6)
		name.SetHExpand(true)
		l := wrapped(d.Label, "drv-label")
		l.SetMaxWidthChars(32)
		name.Append(l)
		if d.Key {
			k := label("key", "drv-key")
			k.SetVAlign(gtk.AlignBaseline)
			name.Append(k)
		}
		g.Attach(name, 0, i, 1, 1)
		amt := label(d.Amount, "drv-amount")
		amt.SetXAlign(1)
		g.Attach(amt, 1, i, 1, 1)
		var bar gtk.Widgetter
		if d.Ignored {
			ig := label("ignored", "drv-ignored")
			ig.SetVAlign(gtk.AlignCenter)
			bar = ig
		} else {
			bar = driverBar(d.BarPx)
		}
		cell := gtk.NewBox(gtk.OrientationHorizontal, 0)
		cell.SetSizeRequest(driverMaxPx, -1)
		cell.Append(bar)
		g.Attach(cell, 2, i, 1, 1)
	}
	return g
}

// driverBar is a Brass line px wide and 4 px high, centred on the row.
func driverBar(px float64) gtk.Widgetter {
	da := gtk.NewDrawingArea()
	w := int(math.Round(px))
	if w < 1 {
		w = 1
	}
	da.SetContentWidth(w)
	da.SetContentHeight(driverBarH)
	da.SetVAlign(gtk.AlignCenter)
	da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairoContext, width, height int) {
		r, g, b := rgb01(colBrass)
		cr.SetSourceRGB(r, g, b)
		cr.Rectangle(0, 0, float64(width), float64(height))
		cr.Fill()
	})
	return da
}

// ---- Crafts ----

// craftRowPx is a step row's height (spec §7.3).
const craftRowPx = 26

func (o *overlay) craftsPanel(limit int) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.AddCSSClass("crafts")
	pages := o.vm.craftPages()
	stack := gtk.NewBox(gtk.OrientationVertical, 0)
	if len(pages) > 1 {
		nav := gtk.NewBox(gtk.OrientationHorizontal, 4)
		nav.AddCSSClass("craft-nav")
		for i, page := range pages {
			name := page
			if name == "" {
				name = "Advice"
			}
			b := gtk.NewButton()
			b.SetFocusable(false)
			b.AddCSSClass("craft-tab")
			b.SetHExpand(true)
			if o.vm.craft.page == page {
				b.AddCSSClass("selected")
			}
			text := label(count(i+1)+"  "+name, "craft-tab-label")
			text.SetXAlign(.5)
			b.SetChild(text)
			b.ConnectClicked(func() { o.command(keyCraftFirst+keyCommand(i), "") })
			nav.Append(b)
		}
		stack.Append(nav)
		limit -= 42
	}
	lines := o.vm.craftPageLines()
	ws := make([]*gtk.Box, len(lines))
	step := 0
	for i, l := range lines {
		w := craftLineWidget(l)
		if l.Summary {
			w.AddCSSClass("craft-summary")
			if i+1 == len(lines) || !lines[i+1].Summary {
				w.AddCSSClass("craft-summary-end")
			}
		}
		if l.Kind == CraftStep {
			if tip, ok := craftTipFor(l); ok {
				o.hoverTip(w, stepTipKey(step, l.Text), func() gtk.Widgetter { return tipFrame(craftTipWidget(tip)) })
			}
			if step++; step == o.opts.DemoTooltip {
				o.demoRow = w
			}
		}
		switch {
		case i == 0:
		case l.Kind == CraftHeading:
			w.SetMarginTop(8)
		case l.Kind == CraftNote && lines[i-1].Kind != CraftNote, l.Kind == craftStatus:
			w.SetMarginTop(8)
		}
		box.Append(w)
		ws[i] = w
	}
	sw := scrolled(box, max(limit-foldPx, listingLinePx))
	o.keepScroll(sw)

	// The fold (spec §7.3): "{n} more below" while lines are hidden below.
	// Lines wrap, so it is counted from the laid-out lines.
	adj := sw.VAdjustment()
	stack.Append(o.withFold(sw, func() string {
		spans := make([]lineSpan, 0, len(ws))
		for _, w := range ws {
			if b, ok := w.ComputeBounds(box); ok {
				spans = append(spans, lineSpan{Top: float64(b.Y()), Height: float64(b.Height())})
			}
		}
		return craftsFoldText(spans, adj.Value(), adj.PageSize(), adj.Upper())
	}))
	return stack
}

// lineSpan is a laid-out line's vertical extent in its panel's content.
type lineSpan struct{ Top, Height float64 }

// The hint takes one row beneath the scrolled content.
const foldPx = listingLinePx

// textDetailsFold is the Details panel's fold line (spec §7.4).
const textDetailsFold = "More below"

// atEnd reports whether a scrolled area shows its end (or all of it).
func atEnd(value, page, upper float64) bool { return value+page >= upper-0.5 }

// detailsFoldText is the Details panel's fold line: "More below" while it
// can scroll and is not at the bottom, else "" (no line).
func detailsFoldText(value, page, upper float64) string {
	if atEnd(value, page, upper) {
		return ""
	}
	return textDetailsFold
}

// craftsFoldText is the Crafts panel's fold line: "{n} more below", n the
// lines below the visible area, while it is not at
// the bottom; "" (no line) otherwise.
func craftsFoldText(spans []lineSpan, value, page, upper float64) string {
	if atEnd(value, page, upper) {
		return ""
	}
	return moreBelowText(hiddenBelow(spans, value+page))
}

// hiddenBelow is how many lines lie below the fold (the content position at
// the visible area's bottom edge): those whose middle is past it.
func hiddenBelow(spans []lineSpan, fold float64) int {
	n := 0
	for _, s := range spans {
		if s.Top+s.Height/2 > fold {
			n++
		}
	}
	return n
}

// craftLineWidget is one line of the Crafts panel. Every right-column
// figure ends at the panel's right padding, so they line up on their right
// edge.
//
// The panel has no side padding of its own: a step row spans its width, so
// its hover band (lrow, as a listing row's) runs from edge to edge, and its
// text starts after padX and the indent; every other line has padX and the
// indent as margins.
func craftLineWidget(l CraftLine) *gtk.Box {
	row := gtk.NewBox(gtk.OrientationHorizontal, 12)
	inset := padX + craftIndentPx(l)
	if classes := craftRowClasses(l.Kind); classes != nil {
		for _, c := range classes {
			row.AddCSSClass(c) // lrow: padX on the right
		}
	} else {
		row.SetMarginStart(inset)
		row.SetMarginEnd(padX)
	}
	class := craftClasses[l.Kind]
	var t *gtk.Label
	switch l.Kind {
	case CraftStep, CraftFact:
		t = wrapped(l.Text, class)
		t.SetVAlign(gtk.AlignCenter)
	default:
		t = wrapped(l.Text, class)
		t.SetVAlign(gtk.AlignStart)
	}
	t.SetHExpand(true)
	if l.Hint != "" && l.Kind == CraftStep {
		left := gtk.NewBox(gtk.OrientationVertical, 1)
		left.SetHExpand(true)
		left.Append(t)
		h := wrapped(l.Hint, "craft-hint")
		h.SetMarginStart(inset)
		left.Append(h)
		left.SetMarginTop(4)
		left.SetMarginBottom(5)
		row.Append(left)
	} else {
		row.Append(t)
	}
	if l.Kind == CraftStep {
		t.SetMarginStart(inset)
		row.SetSizeRequest(-1, craftRowPx)
	}
	if l.Cost != "" && (l.Kind == CraftStep || l.Kind == CraftFact || l.Kind == CraftHeading) {
		class := "craft-cost"
		if l.Kind == CraftHeading {
			class = "craft-heading"
		}
		if l.Kind == CraftFact {
			class = "craft-value"
		}
		c := label(l.Cost, class)
		switch {
		case l.Gain > 0:
			c.AddCSSClass("gain")
		case l.Gain < 0:
			c.AddCSSClass("loss")
		}
		c.SetXAlign(1)
		c.SetVAlign(gtk.AlignCenter)
		if l.Hint != "" {
			c.SetVAlign(gtk.AlignStart)
			c.SetMarginTop(4)
		}
		row.Append(c)
	}
	return row
}

// craftTipWidget is a step's tooltip: a title line as a listing tooltip's
// (the row's text, wrapped rather than cut, and at the right its right-hand
// text in the row's tone),
// then its Details, one Ash line each; a label and value laid out as a fact.
func craftTipWidget(v craftTipView) *gtk.Box {
	root := gtk.NewBox(gtk.OrientationVertical, 2)
	root.AddCSSClass("tip")
	head := gtk.NewBox(gtk.OrientationHorizontal, 12)
	head.SetMarginBottom(8)
	// The whole title, as the row prints it: a long one wraps.
	title := wrapped(v.Title, "tip-title")
	title.SetHExpand(true)
	title.SetVAlign(gtk.AlignBaseline)
	head.Append(title)
	if v.Right != "" {
		r := label(v.Right, "craft-cost")
		switch {
		case v.Gain > 0:
			r.AddCSSClass("gain")
		case v.Gain < 0:
			r.AddCSSClass("loss")
		}
		r.SetVAlign(gtk.AlignBaseline)
		head.Append(r)
	}
	root.Append(head)
	for _, l := range v.Lines {
		if l.Value == "" {
			root.Append(wrapped(l.Label, "craft-tip-line"))
			continue
		}
		row := gtk.NewBox(gtk.OrientationHorizontal, 12)
		k := wrapped(l.Label, "craft-tip-line")
		k.SetHExpand(true)
		row.Append(k)
		v := label(l.Value, "craft-tip-value")
		v.SetXAlign(1)
		v.SetVAlign(gtk.AlignStart)
		row.Append(v)
		root.Append(row)
	}
	return root
}

// sourceGrid lays the Sources lines out in columns: source, price or status,
// listings.
func sourceGrid(lines []detailLine) gtk.Widgetter {
	g := gtk.NewGrid()
	g.SetColumnSpacing(16)
	g.SetRowSpacing(2)
	g.SetMarginStart(14)
	for i, l := range lines {
		for col, text := range l.Cells {
			c := wrapped(text, "detail-text")
			if col == 0 {
				c.SetSizeRequest(76, -1)
			}
			span := 1
			if col == len(l.Cells)-1 && len(l.Cells) < 3 {
				span = 3 - col
			}
			c.SetMaxWidthChars(32)
			g.Attach(c, col, i, span, 1)
		}
	}
	return g
}

// demoTooltip renders the n-th listing row's tooltip, or with the Crafts
// panel open the n-th step's (DemoTooltip), framed as on hover.
func (o *overlay) demoTooltip(n int) *gtk.ScrolledWindow {
	vm := o.vm
	switch vm.Panel {
	case panelCrafts:
		k := 0
		for _, l := range vm.craftPageLines() {
			if l.Kind != CraftStep {
				continue
			}
			if k++; k == n {
				if tip, ok := craftTipFor(l); ok {
					return tipFrame(craftTipWidget(tip))
				}
				return nil
			}
		}
		return nil
	case panelListings:
		r, ok := rowByNumber(vm.listingLines(time.Now()), n)
		if !ok || !r.HasItem {
			return nil
		}
		entries, _ := vm.panelListings()
		v := tooltipFor(vm.cmp, entries[r.Entry], vm.mine(), vm.Unit, vm.rates(), time.Now())
		if !v.OK {
			return nil
		}
		e := entries[r.Entry]
		box := tooltipWidget(v)
		if e.Item != nil {
			box.Prepend(o.iconWidget(benchTile{icon: e.Item.BaseType, title: e.Item.BaseType}))
		}
		return tipFrame(box)
	}
	return nil
}
