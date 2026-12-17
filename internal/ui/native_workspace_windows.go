package ui

import "time"

func (w *nativeWindow) bindModel() {
	vm := w.vm
	vm.solve, vm.refresh = w.solveGoals, w.refresh
	vm.openTargets, vm.redraw = w.startTargets, w.redraw
	vm.startAdvice = w.startCrafts
	vm.stopPlan = func() {
		if w.cancelGoals != nil {
			w.cancelGoals()
		}
	}
	vm.workCtx, vm.post = w.ctx, w.post
}

func (w *nativeWindow) inPlanner() bool {
	if w.vm.desk.open {
		return w.vm.renderPage() == "Plan"
	}
	return w.vm.Panel == panelTargets
}

// Ignore the time and cursor movement accumulated while pinned or expanded.
func (w *nativeWindow) restartDismissal() {
	if w.opts.AutoClose > 0 {
		w.until = time.Now().Add(w.opts.AutoClose)
	}
	if w.handle != 0 && w.opts.CloseOnMouseMove {
		w.prevX, w.prevY = cursor()
	}
}

type nativePage struct {
	pos   [3]int
	label string
	col   int
}

func (w *nativeWindow) redraw() {
	page := ""
	if w.vm.desk.open {
		page = w.vm.renderPage()
	}
	if w.deskPage != page {
		if page == "" && !w.vm.pinned {
			w.restartDismissal()
		}
		if w.pages == nil {
			w.pages = map[string]nativePage{}
		}
		old := w.pages[w.deskPage]
		for i, r := range w.scroll {
			old.pos[i] = r.pos
		}
		if w.input.label != "" {
			old.label, old.col = w.input.label, w.input.column
		}
		w.pages[w.deskPage] = old
		w.resume = w.pages[page]
		w.deskPage = page
		w.owner.refreshHome()
		w.input = nativeInput{}
		w.ignorePlanChar = false
		w.scroll = [3]scrollRegion{}
		for i, v := range w.resume.pos {
			w.scroll[i].pos = v
		}
		w.hits = nil
		w.focusStep = 0
		if page == "Plan" && w.vm.target.chosenRoute != nil {
			w.showLeague = false
		}
	}
	w.refresh()
}

func (w *nativeWindow) paintSize() (int, int) {
	width, height := 564, 824
	switch {
	case w.vm.companionOpen():
		width, height = 530, 660
	case w.vm.desk.open:
		layout := w.vm.panelSize()
		width, height = layout.Width, layout.Height
	case w.vm.Panel == panelTargets:
		width = 954
	case w.vm.Panel == panelFilters:
		width = 708
	}
	area := w.anchor.area
	return min(width, area.W-2*screenMargin), min(height, area.H-2*screenMargin)
}

func (w *nativeWindow) setOpacity(dim bool) {
	alpha := uintptr(255)
	if dim {
		alpha = 235
	}
	windowOpacity.Call(w.handle, 0, alpha, 2) // LWA_ALPHA
	w.dim = dim
}

func (w *nativeWindow) updateAppearance() {
	desk := &w.vm.desk
	if large := desk.open && desk.prefs.Large; large != w.large {
		w.closeFonts()
		w.large = large
		w.openFonts()
	}
	if dim := desk.open && desk.prefs.Dim; dim != w.dim {
		w.setOpacity(dim)
	}
}

// Navigation and the Plan summary stay above the two scrollable columns.
func (c *canvas) workspace(bottom int) {
	vm := c.w.vm
	for _, row := range vm.deskNav() {
		if len(row.buttons) == 0 {
			if row.kind == "warning" {
				c.line(row.label, faceBold, colRust)
			}
			continue
		}
		cell := (c.width + 6) / len(row.buttons)
		h := 36
		for _, b := range row.buttons {
			h = max(h, 10+c.text(rect{0, 0, cell - 14, 10000}, b.label, faceBold, colBone, wordBreak|calculate))
		}
		for i, b := range row.buttons {
			box := rect{c.x + i*cell, c.y, cell - 6, h}
			if b.active {
				c.fill(box, colBrass)
				c.text(rect{box.X + 4, box.Y + 5, box.W - 8, box.H - 10}, b.label, faceBold, colSoot, wordBreak|alignCenter)
				c.hit(box, b.action)
			} else {
				c.button(box, b.label, false, b.action)
			}
		}
		c.y += h + 6
	}
	c.y += 6
	switch vm.renderPage() {
	case "Listings", "Crafts", "Details":
		if vm.renderPage() == "Crafts" {
			c.pages()
		}
		c.scrollArea(0, rect{c.x, c.y, c.width, max(1, bottom-c.y)}, func(col *canvas) {
			switch vm.renderPage() {
			case "Listings":
				col.listings()
			case "Crafts":
				col.crafts()
			case "Details":
				col.details()
			}
		})
		return
	case "Filters":
		c.filters(bottom)
		return
	case "Plan":
		c.line(vm.planSummary(), faceBold, colBrass)
		c.planner(bottom)
		return
	}
	left, right := vm.deskRows()
	if vm.companionOpen() {
		c.scrollArea(0, rect{c.x, c.y, c.width, max(1, bottom-c.y)}, func(col *canvas) { col.form(left) })
		return
	}
	width := (c.width - 28) / 2
	h := max(1, bottom-c.y)
	c.fill(rect{c.x + width + 12, c.y, 1, h}, colSeam)
	for i, rows := range [][]formRow{left, right} {
		c.scrollArea(i, rect{c.x + i*(width+28), c.y, width, h}, func(col *canvas) { col.form(rows) })
	}
}
