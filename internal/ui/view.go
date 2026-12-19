//go:build !windows

package ui

import (
	"pricerth/internal/price"
	"strings"
	"time"

	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

// GTK widget builders for the three blocks: band, answer, actions (overlay
// spec §6). The window's content is rebuilt from the view model on every
// change; the panels are in view_panels.go, the price table in view_asks.go.

// animationsEnabled reports GTK's gtk-enable-animations setting.
func animationsEnabled() bool {
	s := gtk.SettingsGetDefault()
	if s == nil {
		return true
	}
	on, ok := s.ObjectProperty("gtk-enable-animations").(bool)
	return !ok || on
}

func (o *overlay) clearContent() {
	if o.clamp != nil {
		o.clamp.SetChild(nil)
		o.clamp = nil
	}
}

// render replaces the window content with a fresh widget tree built from vm.
func (o *overlay) render() {
	vm := o.vm
	vm.saveDraft()
	dock := int32(vm.windowDock())
	if o.dock.Swap(dock) != dock && o.lastSize[0] > 0 && o.sizes != nil {
		sz := o.lastSize
		o.lastSize = [2]int{}
		o.sizeChanged(sz[0], sz[1])
	}
	// The open panel keeps its scroll position; another panel starts at
	// the top. Only this render's scrolled window stores the position.
	if vm.Panel != o.scrollPanel {
		o.scrollPanel, o.scrollValue = vm.Panel, 0
	}
	o.scrollGen++
	o.afterLayout = nil
	o.forgetTip()
	o.demoRow = nil
	o.targetView = nil
	o.restoreEntry = nil
	root := gtk.NewBox(gtk.OrientationVertical, 0)
	root.AddCSSClass("overlay")
	o.tipParent = root
	root.Append(o.bandWidget())
	width := overlayWidth
	if vm.desk.open {
		width = o.workspaceView(root)
	} else {
		root.Append(o.answerWidget())
		acts := vm.quickActions()
		if len(acts) > 0 {
			root.Append(o.actionsWidget(acts))
		}
		if len(acts) > 5 {
			width = overlayWideWidth
		}
		if vm.Panel != panelNone {
			width = overlayWideWidth
			if vm.Panel == panelTargets {
				width = o.targetsWidth()
			}
			// The full action row can be wider than the panel's default
			// width with the selected desktop font.
			minWidth, _, _, _ := root.Measure(gtk.OrientationHorizontal, -1)
			width = max(width, minWidth)
			_, header, _, _ := root.Measure(gtk.OrientationVertical, width)
			root.Append(o.panelWidget(panelHeight(o.place, header)))
		}
	}
	clamp := clampWidth(root, width)
	var content gtk.Widgetter = clamp
	if n := o.opts.DemoTooltip; n > 0 && vm.Panel != panelNone {
		if tip := o.demoTooltip(n); tip != nil {
			// Screenshots: the tooltip to the right of the window, level
			// with the hovered row, as on hover; moved up to end with the
			// window, as on a monitor (a row scrolled out of view).
			// Measure each column at its own width. A horizontal box can
			// overestimate the height of wrapped labels in the other column.
			pair := gtk.NewGrid()
			pair.SetColumnSpacing(tipGapPx)
			pair.Attach(content, 0, 0, 1, 1)
			tip.SetVAlign(gtk.AlignStart)
			pair.Attach(tip, 1, 0, 1, 1)
			content = pair
			if row := o.demoRow; row != nil {
				row.AddCSSClass("hovered")
				o.afterLayout = append(o.afterLayout, func() {
					if b, ok := row.ComputeBounds(clamp); ok {
						_, h, _, _ := tip.Measure(gtk.OrientationVertical, tooltipWidth)
						tip.SetMarginTop(max(min(int(b.Y()), clamp.Height()-h), 0))
					}
				})
			}
		}
	}
	o.clearContent()
	o.clamp = clamp
	o.window.SetChild(content)
	// Give the new tree a key target immediately when replacing the focused
	// planner entry. Otherwise the first keystroke can vanish before layout.
	if vm.desk.find.active {
		clamp.SetFocusable(true)
		clamp.GrabFocus()
	}
	if e := o.restoreEntry; e != nil {
		e.GrabFocusWithoutSelecting()
		e.SetPosition(-1)
	}
	if v := o.targetView; v != nil && v.preview == nil {
		v.search.GrabFocusWithoutSelecting()
	}
}

// clampWidth holds child at exactly width px (more only when its minimum
// needs it): a scrolled window that never scrolls and does not pass the
// child's natural width on, so long text ellipsizes or wraps instead of
// widening the window.
func clampWidth(child gtk.Widgetter, width int) *gtk.ScrolledWindow {
	sw := gtk.NewScrolledWindow()
	sw.AddCSSClass("clamp")
	sw.SetPolicy(gtk.PolicyNever, gtk.PolicyNever)
	sw.SetPropagateNaturalWidth(false)
	sw.SetPropagateNaturalHeight(true)
	sw.SetSizeRequest(width, -1)
	sw.SetChild(child)
	return sw
}

// ---- band ----

// Keep short names and facts on one line. Measure the actual labels so a
// long base or a substituted font can never squeeze out item state.
func (o *overlay) bandWidget() gtk.Widgetter {
	b := o.vm.band()
	nameClass := b.Rarity
	if b.Plain {
		nameClass = "plain"
	}
	name := wrapped(b.Title, "item-name", nameClass)
	facts := wrapped(b.text(), "band-facts")
	if b.Corrupted != "" {
		prefix := strings.TrimSuffix(b.text(), b.Corrupted)
		facts.SetMarkup(glib.MarkupEscapeText(prefix) + `<span foreground="` + colRust + `" weight="600">` +
			glib.MarkupEscapeText(b.Corrupted) + "</span>")
	}
	// Measure before wrapping to get the complete text width.
	_, nw, _, _ := name.Measure(gtk.OrientationHorizontal, -1)
	_, fw, _, _ := facts.Measure(gtk.OrientationHorizontal, -1)
	room := overlayWidth - 2*padX - 2 - 130
	if o.vm.res != nil {
		room -= 123
	}
	if o.vm.desk.open {
		room = o.vm.desk.prefs.Width - 250
		if o.vm.companionOpen() {
			room = 245
		}
	}
	t := o.vm.headerTile()
	if t.icon != "" {
		room -= t.size() + 8
	}
	stack := nw+fw+12 > room
	box := gtk.NewBox(gtk.OrientationHorizontal, 12)
	if stack {
		box = gtk.NewBox(gtk.OrientationVertical, 1)
	} else {
		name.SetVAlign(gtk.AlignBaseline)
		facts.SetVAlign(gtk.AlignBaseline)
		facts.SetXAlign(1)
		facts.SetHExpand(true)
	}
	header := gtk.NewBox(gtk.OrientationHorizontal, 8)
	header.AddCSSClass("band")
	if b.Rarity != "" {
		header.AddCSSClass(b.Rarity)
	}
	box.SetHExpand(true)
	box.SetVAlign(gtk.AlignCenter)
	if t.icon != "" {
		header.Append(o.iconWidget(t))
	}
	// Only the title is draggable. Buttons and planner gestures keep
	// their normal input even when the window stays on top.
	o.dragHandle = gtk.NewWindowHandle()
	o.dragHandle.SetHExpand(true)
	o.dragHandle.SetChild(box)
	header.Append(o.dragHandle)
	box.Append(name)
	if b.text() != "" {
		box.Append(facts)
	}
	stackControls := o.vm.res != nil && !o.vm.desk.open && (nw > room || fw > room)
	o.pinButton = targetButton("", "pin-control", func() { o.command(keyPin, "") })
	o.pinButton.SetVAlign(gtk.AlignCenter)
	o.updatePin()
	if o.vm.res != nil {
		text := "F3  Workspace"
		if o.vm.desk.open {
			text = "F3  Compact"
		}
		expand := targetButton(text, "target-grade", o.vm.toggleWorkspace)
		if o.vm.live != nil {
			expand.SetTooltipText("Open this item in a separate workspace")
		}
		expand.SetVAlign(gtk.AlignCenter)
		if stackControls {
			// Reserve the title width even after pinning a long item name.
			rail := gtk.NewBox(gtk.OrientationVertical, 4)
			rail.SetVAlign(gtk.AlignCenter)
			header.Append(rail)
			rail.Append(expand)
			rail.Append(o.pinButton)
		} else {
			header.Append(expand)
		}
	}
	if !o.vm.desk.open && !stackControls {
		header.Append(o.pinButton)
	}
	if o.release != nil && o.vm.desk.open {
		hide := targetButton("Hide", "target-grade", func() { o.vm.cancelKeyTest(); o.window.SetVisible(false) })
		hide.SetVAlign(gtk.AlignCenter)
		hide.SetTooltipText("Restore this workspace from the tray")
		header.Append(hide)
	}
	closeButton := targetButton("×", "close-control", o.close)
	closeButton.SetVAlign(gtk.AlignCenter)
	if o.vm.live != nil {
		closeButton.SetTooltipText("Close this window and return to popups")
	} else {
		closeButton.SetTooltipText("Close this price check")
	}
	header.Append(closeButton)
	return header
}

// Updating only the button preserves the current search text and position
// in the planner, even while a long branch is open.
func (o *overlay) updatePin() {
	o.dragHandle.SetCanTarget(o.vm.pinned)
	if o.vm.pinned {
		o.dragHandle.SetCursorFromName("move")
		o.dragHandle.SetTooltipText("Drag the title to move this window")
	}
	text, style := "F2  Pin", "target-button-label"
	help := "Keep this check open while you inspect other items"
	if o.vm.pinned {
		text, style, help = "F2  Pinned", "pin-active", "Drag the title to move. Unpin to resume automatic closing."
	}
	if o.vm.live != nil {
		if o.vm.res != nil {
			text, style, help = "F2  Pin copy", "target-button-label", "Keep this item in a separate movable popup"
		} else {
			text, style, help = "Live checks", "pin-active", "Each check appears here. Close to return to popups."
			o.pinButton.SetFocusable(false)
			o.pinButton.SetCanTarget(false)
		}
	}
	l := label(text, style)
	l.SetXAlign(.5)
	o.pinButton.SetChild(l)
	o.pinButton.SetTooltipText(help)
}

// ---- answer ----

func (o *overlay) answerWidget() gtk.Widgetter {
	a := o.vm.answer()
	box := gtk.NewBox(gtk.OrientationVertical, 4)
	box.AddCSSClass("answer")
	f := &o.vm.filters
	if f.problem != "" && o.vm.Panel != panelFilters {
		box.Append(wrapped("Price unchanged. Open Filters to retry.", "target-warning"))
	} else if f.active() || f.pending {
		box.Append(label(f.summary(), "target-current"))
	}
	switch a.Kind {
	case answerChecking:
		box.Append(o.progressLine())
		l := label(a.Sentence, "checking")
		l.SetMarginTop(8)
		box.Append(l)
		if a.Hint != "" { // the trade search's progress, Ash 14
			box.Append(wrapped(a.Hint, "hint"))
		}
	case answerMessage:
		head := gtk.NewBox(gtk.OrientationHorizontal, 12)
		title := wrapped(a.Title, "small-headline")
		title.SetHExpand(true)
		head.Append(title)
		closeHint := label("Esc to close", "hint")
		closeHint.SetVAlign(gtk.AlignStart)
		head.Append(closeHint)
		box.Append(head)
		box.Append(wrapped(a.Sentence, "message"))
		if a.OwnListing != "" {
			box.Append(wrapped(a.OwnListing, "meaning"))
		}
		if a.Hint != "" {
			h := wrapped(a.Hint, "hint")
			h.SetMarginTop(4)
			box.Append(h)
		}
		for _, c := range a.Cautions { // a result without a price (spec §9)
			box.Append(cautionWidget(c))
		}
	case answerPrice:
		box.Append(o.headlineWidget(a))
		if a.Meaning != "" {
			box.Append(wrapped(a.Meaning, "meaning"))
		}
		if a.MeaningNext != "" { // the floor state: the meaning moved down a line
			box.Append(wrapped(a.MeaningNext, "evidence"))
		}
		if a.Bound != "" { // a floor or a ceiling: what the "over" or "under" is
			box.Append(cautionWidget(a.Bound))
		}
		if a.OwnListing != "" {
			box.Append(wrapped(a.OwnListing, "own-ask"))
		}
		if o.vm.Panel != panelNone && o.vm.Panel != panelFilters {
			for _, e := range a.Evidence {
				box.Append(wrapped(e, "evidence"))
			}
		}
		if a.Hint != "" { // a partial price: the trade search's progress, Ash 14
			box.Append(wrapped(a.Hint, "hint"))
		}
		// In Crafts, reserve the height of the comparison tables for the
		// decision. Keep the current estimate, confidence and cautions.
		if o.vm.Panel == panelListings && len(a.Defences) > 0 {
			box.Append(comparisonGrid(a.Defences))
		}
		if o.vm.Panel == panelListings && len(a.Asks.Rows) > 0 {
			box.Append(askWidget(a.Asks))
		}
		if a.Trust.Show {
			box.Append(trustWidget(a.Trust))
		}
		for _, c := range a.Cautions {
			box.Append(cautionWidget(c))
		}
	}
	if o.vm.priceCard() {
		if title, verdict := o.vm.priceAdvice(); title != "" {
			if verdict != "" {
				box.Append(wrapped(verdict, "evidence"))
			}
			box.Append(targetButton("S   "+title, "target-grade", func() { o.command(keyCrafts, "") }))
		}
	}
	return box
}

func (o *overlay) priceGuide(p *price.ListingPrices) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 10)
	row.SetHomogeneous(true)
	row.AddCSSClass("asks")
	for _, pair := range []struct {
		name   string
		amount float64
	}{
		{"Quick sale", p.Quick}, {"Fair market", p.Fair}, {"Patient sale", p.Patient},
	} {
		col := gtk.NewBox(gtk.OrientationVertical, 2)
		col.Append(wrapped(pair.name, "ask-heading"))
		col.Append(wrapped(o.vm.estimateText(pair.amount), "ask-price"))
		row.Append(col)
	}
	return row
}

// headlineWidget is "[qualifier] NUMBER unit" on one baseline, with the
// other units right-aligned beside it.
func (o *overlay) headlineWidget(a answerView) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	row.SetMarginBottom(4)
	head := gtk.NewBox(gtk.OrientationHorizontal, 7)
	head.SetHExpand(true)
	head.SetVAlign(gtk.AlignCenter)
	if a.Qualifier != "" {
		q := label(a.Qualifier, "qualifier")
		q.SetVAlign(gtk.AlignBaseline)
		head.Append(q)
	}
	n := label(a.Numeral, "numeral")
	n.SetVAlign(gtk.AlignBaseline)
	if !o.priceShown {
		o.priceShown = true
		if o.motion {
			n.AddCSSClass("fade-in")
		}
	}
	head.Append(n)
	u := label(a.UnitWord, "unit-word")
	u.SetVAlign(gtk.AlignBaseline)
	head.Append(u)
	row.Append(head)

	if len(a.Others) > 0 {
		others := gtk.NewBox(gtk.OrientationVertical, 3)
		others.SetHAlign(gtk.AlignEnd)
		others.SetVAlign(gtk.AlignCenter)
		for _, ou := range a.Others {
			unit := ou.Unit
			b := gtk.NewButton()
			b.AddCSSClass("other-unit")
			b.SetFocusable(false) // keep key focus on the window
			l := label(ou.Text)
			l.SetXAlign(1)
			link := gtk.NewBox(gtk.OrientationHorizontal, 7)
			link.Append(l)
			key := label(strings.ToUpper(string(unit)[:1]), "keycap")
			key.SetXAlign(0.5)
			key.SetVAlign(gtk.AlignCenter)
			link.Append(key)
			b.SetChild(link)
			b.SetHAlign(gtk.AlignEnd)
			b.SetTooltipText("Show prices in " + string(unit))
			b.ConnectClicked(func() { o.switchUnit(unit) })
			others.Append(b)
		}
		row.Append(others)
	}
	return row
}

func trustWidget(t trustView) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	row.AddCSSClass("trust")
	level := label(t.Text, "trust-level")
	level.SetVAlign(gtk.AlignStart)
	row.Append(level)
	if t.Reason != "" {
		l := wrapped(t.Reason, "trust-text")
		l.SetHExpand(true)
		l.SetXAlign(1)
		row.Append(l)
	}
	return row
}

func cautionWidget(text string) gtk.Widgetter {
	return markedLine(text, "caution-mark", "caution")
}

func markedLine(text, marker, style string) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 9)
	mark := gtk.NewBox(gtk.OrientationHorizontal, 0)
	mark.AddCSSClass(marker)
	mark.SetVAlign(gtk.AlignStart)
	mark.SetHAlign(gtk.AlignStart)
	mark.SetMarginTop(7) // centred on the first line of 14 px text
	row.Append(mark)
	l := wrapped(text, style)
	l.SetHExpand(true)
	row.Append(l)
	return row
}

// progressLine is the 2 px Brass line that slides while waiting (static
// when motion is off).
func (o *overlay) progressLine() gtk.Widgetter {
	da := gtk.NewDrawingArea()
	da.SetContentHeight(2)
	da.SetHExpand(true)
	var start int64
	pos := 0.0 // 0..1 of the way across
	da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairoContext, w, h int) {
		seg := float64(w) / 3
		x := -seg + pos*(float64(w)+seg)
		if !o.motion {
			x = 0
		}
		r, g, b := rgb01(colBrass)
		cr.SetSourceRGB(r, g, b)
		cr.Rectangle(x, 0, seg, float64(h))
		cr.Fill()
	})
	if o.motion {
		const period = 1400 * time.Millisecond
		da.AddTickCallback(func(_ gtk.Widgetter, clock frameClocker) bool {
			t := frameTime(clock)
			if start == 0 {
				start = t
			}
			pos = float64((t-start)%period.Microseconds()) / float64(period.Microseconds())
			da.QueueDraw()
			return true
		})
	}
	return da
}

// ---- actions ----

func (o *overlay) actionsWidget(acts []actionView) gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 4)
	row.AddCSSClass("actions")
	if len(acts) > 4 {
		row.AddCSSClass("compact")
	}
	for _, a := range acts {
		if a.Right {
			spacer := gtk.NewBox(gtk.OrientationHorizontal, 0)
			spacer.SetHExpand(true)
			row.Append(spacer)
		}
		row.Append(o.actionButton(a))
	}
	return row
}

func (o *overlay) actionButton(a actionView) gtk.Widgetter {
	b := gtk.NewButton()
	b.AddCSSClass("action")
	if a.Open {
		b.AddCSSClass("open")
	}
	// Not focusable: Enter is PoE2's chat key and must never press an action.
	b.SetFocusable(false)
	inner := gtk.NewBox(gtk.OrientationHorizontal, 7)
	cap := label(a.Key, "keycap")
	cap.SetXAlign(0.5)
	cap.SetVAlign(gtk.AlignCenter)
	inner.Append(cap)
	word := label(a.Label, "action-label")
	word.SetVAlign(gtk.AlignCenter)
	inner.Append(word)
	b.SetChild(inner)
	cmd := a.Cmd
	b.ConnectClicked(func() { o.command(cmd, "") })
	return b
}

// ---- helpers ----

// wrapped is a label that wraps at word boundaries.
func wrapped(text string, classes ...string) *gtk.Label {
	l := label(text, classes...)
	l.SetWrap(true)
	l.SetWrapMode(pango.WrapWordChar)
	return l
}
