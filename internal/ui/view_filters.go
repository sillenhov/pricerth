//go:build !windows

package ui

import (
	"context"

	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

func (o *overlay) applyFilters() {
	before := o.vm.res
	id, choices, run := o.vm.beginFilters()
	if o.filterCancel != nil {
		o.filterCancel()
		o.filterCancel = nil
	}
	o.afterFilters(o.vm.res != before)
	if !run {
		return
	}
	ctx, cancel := context.WithCancel(o.ctx)
	o.filterCancel = cancel
	go func() {
		defer cancel()
		res := o.opts.Reprice(ctx, choices)
		glib.IdleAdd(func() {
			if o.closed.Load() || !o.vm.finishFilters(id, res) {
				return
			}
			o.filterCancel = nil
			o.afterFilters(o.vm.res != before)
		})
	}()
}

func (o *overlay) afterFilters(changed bool) {
	if changed {
		if o.craftCancel != nil {
			o.craftCancel()
			o.craftCancel = nil
		}
		if o.vm.Panel == panelCrafts {
			o.startCrafts()
		}
	}
	o.render()
}

func (o *overlay) filtersPanel(limit int) gtk.Widgetter {
	s := &o.vm.filters
	box := gtk.NewBox(gtk.OrientationVertical, 7)
	box.AddCSSClass("filter-panel")
	header := gtk.NewBox(gtk.OrientationVertical, 4)
	title := gtk.NewBox(gtk.OrientationHorizontal, 6)
	name := label("Adjust price", "target-title")
	name.SetHExpand(true)
	title.Append(name)
	title.Append(label("This item only", "target-caption"))
	header.Append(title)
	header.Append(wrapped("Raise a weight to give that stat more influence. Require excludes items below your roll, even when the search widens.", "target-caption"))
	columns := gtk.NewBox(gtk.OrientationHorizontal, 9)
	columns.AddCSSClass("filter-head")
	stat := label("Stat on this item", "group-heading")
	stat.SetHExpand(true)
	columns.Append(stat)
	for i, word := range []string{"Weight", "Match"} {
		col := label(word, "group-heading")
		col.SetSizeRequest([]int{120, 96}[i], -1)
		col.SetXAlign(.5)
		columns.Append(col)
	}
	header.Append(columns)
	box.Append(header)

	footer := gtk.NewBox(gtk.OrientationVertical, 6)
	status, style := s.summary(), "target-caption"
	switch {
	case s.problem != "":
		status, style = s.problem, "target-warning"
	case s.pending:
		status = "Searching… The previous price stays visible."
	case s.dirty():
		status, style = "Changes not applied", "target-warning"
	case s.active():
		if o.vm.res.Headline.IsZero() {
			status = "No estimate with these filters"
		} else {
			status = plural(o.vm.res.Listings, "listing", "listings") + " used for this estimate"
		}
	}
	footer.Append(wrapped(status, style))
	controls := gtk.NewBox(gtk.OrientationHorizontal, 8)
	reset := targetButton("Reset to defaults", "filter-reset", func() { s.reset(); o.applyFilters() })
	reset.SetSensitive(s.dirty() || s.active() || s.pending)
	controls.Append(reset)
	spacer := gtk.NewBox(gtk.OrientationHorizontal, 0)
	spacer.SetHExpand(true)
	controls.Append(spacer)
	apply := targetButton("Apply & reprice", "intent-add", o.applyFilters)
	apply.SetSensitive(s.canApply())
	controls.Append(apply)
	footer.Append(controls)

	body := gtk.NewBox(gtk.OrientationVertical, 0)
	for i, r := range s.rows {
		row := gtk.NewBox(gtk.OrientationHorizontal, 9)
		row.AddCSSClass("filter-row")
		if s.changed(i) {
			row.AddCSSClass("modified")
		}
		text := wrapped(r.Label, "target-step-text")
		text.SetHExpand(true)
		row.Append(text)
		if r.LockOnly {
			only := label("Lock only", "target-caption")
			only.SetSizeRequest(120, -1)
			only.SetXAlign(.5)
			row.Append(only)
		} else {
			group := gtk.NewBox(gtk.OrientationHorizontal, 4)
			group.SetVAlign(gtk.AlignCenter)
			minus := targetButton("−", "filter-adjust", func() { s.adjust(i, -1); o.render() })
			minus.SetSensitive(s.draft[i].Weight > 0.5)
			group.Append(minus)
			value := label(s.weight(i), "target-amount")
			value.SetXAlign(.5)
			value.SetSizeRequest(48, -1)
			group.Append(value)
			plus := targetButton("+", "filter-adjust", func() { s.adjust(i, 1); o.render() })
			plus.SetSensitive(s.draft[i].Weight < 3)
			group.Append(plus)
			row.Append(group)
		}
		word, class := "Require", "filter-lock"
		if s.required(i) {
			word, class = "✓ Required", "intent-keep"
		}
		b := targetButton(word, class, func() { s.toggle(i); o.render() })
		b.SetSizeRequest(96, -1)
		b.SetVAlign(gtk.AlignCenter)
		row.Append(b)
		body.Append(row)
	}
	body.SetSensitive(!s.pending)
	width := overlayWideWidth - 2*padX - 2
	_, top, _, _ := header.Measure(gtk.OrientationVertical, width)
	_, bottom, _, _ := footer.Measure(gtk.OrientationVertical, width)
	sw := scrolled(body, max(52, limit-top-bottom-14-foldPx))
	o.keepScroll(sw)
	adj := sw.VAdjustment()
	box.Append(o.withFold(sw, func() string { return detailsFoldText(adj.Value(), adj.PageSize(), adj.Upper()) }))
	box.Append(footer)
	return box
}
