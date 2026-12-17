package ui

import (
	"context"

	"pricerth/internal/price"
)

// applyFilters starts a new check on the current item. Reset cancels any
// outstanding request and restores the original result locally.
func (w *nativeWindow) applyFilters(reset bool) {
	vm := w.vm
	s := &vm.filters
	if w.opts.Reprice == nil || s.original == nil || !reset && !s.canApply() {
		return
	}
	if w.cancelFilters != nil {
		w.cancelFilters()
		w.cancelFilters = nil
	}
	if reset {
		s.reset()
	}
	before := vm.res
	id, choices, search := vm.beginFilters()
	if !search {
		w.afterFilters(before)
		return
	}
	w.refresh()
	ctx, cancel := context.WithCancel(w.ctx)
	w.cancelFilters = cancel
	go func() {
		defer cancel()
		res := w.opts.Reprice(ctx, choices)
		if ctx.Err() != nil {
			return
		}
		w.post(func() {
			if vm.finishFilters(id, res) {
				w.cancelFilters = nil
				w.afterFilters(before)
			}
		})
	}()
}

func (w *nativeWindow) afterFilters(before *price.Result) {
	if w.vm.res != before {
		// The old advisor priced different listings. Its reports must
		// neither replace the new result nor change the active tab.
		if w.cancelCrafts != nil {
			w.cancelCrafts()
			w.cancelCrafts = nil
		}
		switch w.vm.Panel {
		case panelCrafts, panelListings, panelDetails:
			w.detail = ""
			w.scroll[0].pos = 0
			if w.vm.Panel == panelCrafts {
				w.startCrafts()
			}
		}
	}
	w.refresh()
}

func (c *canvas) filterButton(box rect, label string, selected, enabled bool, click func()) {
	if enabled {
		c.button(box, label, selected, click)
		return
	}
	c.fill(box, mixHex(colSoot, colSlate, .60))
	c.text(box, label, faceText, colAsh, alignCenter|singleLine)
}

const (
	filterWeightWidth  = 154
	filterRequireWidth = 120
	filterToolsWidth   = filterWeightWidth + filterRequireWidth + 12
)

// Keep the commands and column headings outside the scrolling rows so
// every modifier can be compared at the same weight and minimum.
func (c *canvas) filters(bottom int) {
	w := c.w
	s := &w.vm.filters
	c.text(rect{c.x, c.y, c.width - 340, 33}, "Price filters", faceTitle, colBone, singleLine)
	if c.width >= 625 {
		c.text(rect{c.x + 145, c.y, c.width - 485, 33}, "This item only", faceSmall, colAsh, singleLine)
	}
	apply := "Apply & reprice"
	if s.pending {
		apply = "Checking…"
	}
	c.filterButton(rect{c.x + c.width - 326, c.y, 156, 33}, "Reset to defaults", false, s.pending || s.active() || s.dirty(), func() { w.applyFilters(true) })
	c.filterButton(rect{c.x + c.width - 162, c.y, 162, 33}, apply, true, s.canApply(), func() { w.applyFilters(false) })
	c.y += 39
	c.line("Weight changes how much a modifier affects the estimate. Require keeps only listings with at least the roll shown.", faceText, colAsh)
	switch {
	case s.problem != "":
		c.line(s.problem, faceText, colRust)
	case s.pending:
		c.line("Searching… The previous price stays visible.", faceBold, colBrass)
	case s.dirty():
		c.line("Changes ready to apply", faceBold, colBrass)
	case s.active():
		status := s.summary()
		if w.vm.res.Headline.IsZero() {
			status += "  ·  No estimate"
		} else if w.vm.res.Listings > 0 {
			status += "  ·  " + plural(w.vm.res.Listings, "listing", "listings") + " used"
		}
		c.line(status, faceBold, colBrass)
	default:
		c.line(s.summary(), faceBold, colBrass)
	}
	c.rule()
	// The scrolling area reserves nine pixels for its scrollbar.
	right := c.x + c.width - 9
	c.text(rect{c.x + 7, c.y, c.width - filterToolsWidth - 24, 24}, "Modifier on this item", faceBold, colAsh, singleLine)
	c.text(rect{right - filterToolsWidth, c.y, filterWeightWidth, 24}, "Weight", faceBold, colAsh, alignCenter|singleLine)
	c.text(rect{right - filterRequireWidth, c.y, filterRequireWidth, 24}, "At least yours", faceBold, colAsh, alignCenter|singleLine)
	c.y += 27
	c.y += c.scrollArea(0, rect{c.x, c.y, c.width, max(1, bottom-c.y)}, func(col *canvas) {
		for i, row := range s.rows {
			col.filterRow(i, row)
		}
	})
}

func (c *canvas) filterRow(i int, row price.FilterRow) {
	s := &c.w.vm.filters
	label := rect{c.x + 7, c.y + 7, c.width - filterToolsWidth - 20, 10000}
	label.H = c.text(label, row.Label, faceText, colBone, wordBreak|calculate)
	h := max(44, label.H+14)
	label.Y = c.y + (h-label.H)/2
	if s.changed(i) {
		c.fill(rect{c.x, c.y + 5, 3, h - 10}, colBrass)
	}
	c.text(label, row.Label, faceText, colBone, wordBreak)
	x, y := c.x+c.width-filterToolsWidth, c.y+(h-32)/2
	if row.LockOnly {
		c.text(rect{x, y, filterWeightWidth, 32}, "Lock only", faceText, colAsh, alignCenter|singleLine)
	} else {
		weight := s.draft[i].Weight
		c.filterButton(rect{x, y, 36, 32}, "−", false, !s.pending && weight > 0.5, func() { s.adjust(i, -1) })
		c.text(rect{x + 36, y, filterWeightWidth - 72, 32}, s.weight(i), faceBold, colBone, alignCenter|singleLine)
		c.filterButton(rect{x + filterWeightWidth - 36, y, 36, 32}, "+", false, !s.pending && weight < 3, func() { s.adjust(i, 1) })
	}
	word := "Require"
	if s.required(i) {
		word = "Required"
	}
	c.filterButton(rect{c.x + c.width - filterRequireWidth, y, filterRequireWidth, 32}, word, s.required(i), !s.pending, func() { s.toggle(i) })
	c.y += h
	c.fill(rect{c.x, c.y - 1, c.width, 1}, colSeam)
}
