//go:build !windows

package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func (o *overlay) workspaceView(root *gtk.Box) int {
	o.dropItem = nil
	vm := o.vm
	o.deskPage = vm.renderPage()
	if o.pages == nil {
		o.pages = map[string]*[3]float64{}
		o.editFocus = map[string]string{}
	}
	if o.pages[o.deskPage] == nil {
		o.pages[o.deskPage] = new([3]float64)
	}
	o.deskScroll = o.pages[o.deskPage]
	o.debugf("Workspace page %s", vm.pageTitle(o.deskPage))
	p := vm.desk.prefs
	if p.Large {
		root.AddCSSClass("large")
	}
	if p.Dim {
		root.AddCSSClass("dim")
	}
	size := vm.panelSize()
	width, h := size.Width, size.Height
	if vm.companionOpen() {
		width, h = 500, 636
	}
	if o.place.haveArea {
		width = min(width, max(overlayWideWidth, o.place.area.W-2*screenMargin))
		h = min(h, o.place.area.H-2*screenMargin)
	}
	nav := gtk.NewBox(gtk.OrientationVertical, 6)
	nav.AddCSSClass("workspace-nav")
	o.form(nav, vm.deskNav())
	root.Append(nav)
	_, head, _, _ := root.Measure(gtk.OrientationVertical, width)
	limit := max(225, h-head-22)
	switch vm.renderPage() {
	case "Listings":
		root.Append(o.listingsPanel(limit))
		return width
	case "Details":
		root.Append(o.detailsPanel(limit))
		return width
	case "Crafts":
		root.Append(o.craftsPanel(limit))
		return width
	case "Plan":
		root.Append(o.planPanel(limit, vm.narrowCraft(width)))
		return width
	}
	a, b := vm.deskRows()
	if o.opts.Debug {
		if o.deskPage == "Display" {
			s := &vm.desk.settings
			o.debugf("Settings tab %s tool %s search length %d", s.tab, s.tools.tab, len(s.query))
		}
		if o.deskPage == "Sandbox" {
			s := &vm.desk.sim
			o.debugf("Bench frame %d choices %d editing %t", s.current, len(s.actions), s.edit != nil)
		}
		if o.deskPage == "Filters" {
			o.debugf("Filters draft %t preview %t active %t", vm.filters.dirty(), vm.filters.preview != nil, vm.filters.active())
		}
	}
	grid := gtk.NewBox(gtk.OrientationHorizontal, 0)
	grid.AddCSSClass("target-panel")
	grid.SetHomogeneous(true)
	layout := vm.benchLayout(width, b)
	if len(layout.header) > 0 {
		b = b[1:]
	} else if layout.side == 0 {
		a = append(a, b...)
	}
	for i, rs := range [][]formRow{a, b} {
		if i == 1 && vm.companionOpen() {
			break
		}
		if layout.side >= 0 && i != layout.side {
			continue
		}
		col := gtk.NewBox(gtk.OrientationVertical, 0)
		col.SetHExpand(true)
		height := limit
		if len(layout.header) > 0 && (i == 1 || layout.side >= 0) {
			header := gtk.NewBox(gtk.OrientationVertical, 8)
			header.AddCSSClass("workspace-pane")
			header.AddCSSClass("fixed-gear")
			o.form(header, layout.header)
			w := width
			if layout.side < 0 {
				w /= 2
			}
			_, h, _, _ := header.Measure(gtk.OrientationVertical, w-2)
			height = max(62, limit-h)
			col.Append(header)
		}
		box := gtk.NewBox(gtk.OrientationVertical, 9)
		box.AddCSSClass("workspace-pane")
		if i == 0 {
			box.AddCSSClass("target-left")
		}
		o.form(box, rs)
		sw := targetScroll(height)
		sw.SetChild(box)
		o.restoreScroll(sw, &o.deskScroll[i])
		col.Append(sw)
		grid.Append(col)
	}
	root.Append(grid)
	return width
}
