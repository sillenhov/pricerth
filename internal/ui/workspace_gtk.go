//go:build !windows

package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func (o *overlay) workspaceView(root *gtk.Box) int {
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
	layout := vm.panelSize()
	width, h := layout.Width, layout.Height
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
	case "Filters":
		root.Append(o.filtersPanel(limit))
		return width
	case "Crafts":
		root.Append(o.craftsPanel(limit))
		return width
	case "Plan":
		root.Append(o.targetsPanel(limit))
		return width
	}
	a, b := vm.deskRows()
	grid := gtk.NewBox(gtk.OrientationHorizontal, 0)
	grid.AddCSSClass("target-panel")
	grid.SetHomogeneous(true)
	for i, rs := range [][]formRow{a, b} {
		if i == 1 && vm.companionOpen() {
			break
		}
		box := gtk.NewBox(gtk.OrientationVertical, 9)
		box.AddCSSClass("workspace-pane")
		if i == 0 {
			box.AddCSSClass("target-left")
		}
		o.form(box, rs)
		sw := targetScroll(limit)
		sw.SetChild(box)
		o.restoreScroll(sw, &o.deskScroll[i])
		grid.Append(sw)
	}
	root.Append(grid)
	return width
}
