package ui

import (
	"fmt"
	"maps"
)

type panelLayout struct{ Width, Height, Dock int }

func validSize(w, h int) bool { return w >= 840 && w <= 1800 && h >= 540 && h <= 1300 }
func (vm *viewModel) renderPage() string {
	if vm.desk.find.active {
		if vm.desk.find.tool != "" {
			return vm.desk.find.tool
		}
		return "Find"
	}
	if vm.currentPanel() == "Listings" && vm.desk.inspect.listing != nil {
		return "Item comparison"
	}
	return vm.currentPanel()
}
func (vm *viewModel) panelSize() panelLayout {
	p := vm.desk.prefs
	l := p.Panels[vm.currentPanel()]
	if !validSize(l.Width, l.Height) {
		return panelLayout{Width: p.Width, Height: p.Height}
	}
	if l.Dock < 0 || l.Dock > 5 {
		l.Dock = 0
	}
	return l
}
func (vm *viewModel) windowDock() int {
	if !vm.desk.open {
		return 0
	}
	return vm.panelSize().Dock
}
func dockPosition(r rect, dock, w, h int) (x, y int) {
	dx, dy := max(0, r.W-w), max(0, r.H-h)
	x, y = r.X+min(12, dx/2), r.Y+min(12, dy/2)
	if dock == 2 || dock == 4 {
		x = r.X + dx - min(12, dx/2)
	}
	if dock == 3 || dock == 4 {
		y = r.Y + dy - min(12, dy/2)
	}
	if dock == 5 {
		x, y = r.X+dx/2, r.Y+dy/2
	}
	return
}
func (vm *viewModel) layoutRows() []formRow {
	p := &vm.desk.prefs
	name := vm.currentPanel()
	l := vm.panelSize()
	apply := func(n panelLayout) {
		p.Panels = maps.Clone(p.Panels)
		if p.Panels == nil {
			p.Panels = map[string]panelLayout{}
		}
		if n.Width == 0 {
			delete(p.Panels, name)
		} else {
			p.Panels[name] = n
		}
		vm.saveDisplay()
	}
	change := func(dw, dh int) func() {
		return func() {
			n := l
			n.Width = min(1800, max(840, l.Width+dw))
			n.Height = min(1300, max(540, l.Height+dh))
			apply(n)
		}
	}
	rows := []formRow{heading(pageLabel(name) + " · window layout")}
	if name != "Companion" {
		rows = append(rows, fact("Preferred size", fmt.Sprintf("%d × %d", l.Width, l.Height)), buttons(button("Narrower", change(-80, 0)), button("Wider", change(80, 0)), button("Shorter", change(0, -60)), button("Taller", change(0, 60))))
	}
	var bs []formButton
	for i, s := range []string{"Automatic", "Top left", "Top right", "Bottom left", "Bottom right", "Centre"} {
		bs = append(bs, formButton{s, func() { n := l; n.Dock = i; apply(n) }, l.Dock == i})
		if len(bs) == 3 {
			rows = append(rows, buttons(bs...))
			bs = nil
		}
	}
	bs = []formButton{button("Reset layout", func() { apply(panelLayout{}) }), formButton{"Large text", func() { p.Large = !p.Large; vm.saveDisplay() }, p.Large}}
	if vm.desk.items.open != nil && !vm.home && name != "Companion" && vm.item != nil {
		bs = append(bs, button("Detach copy", vm.detachPanel))
	}
	return append(rows, buttons(bs...))
}
