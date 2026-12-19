//go:build !windows

package ui

import "github.com/diamondburned/gotk4/pkg/gtk/v4"

func (o *overlay) form(box *gtk.Box, rows []formRow) {
	for _, r := range rows {
		switch {
		case len(r.table) > 0:
			box.Append(totalTable(r.table))
		case len(r.tiles) > 0:
			box.Append(o.tileRow(r.tiles))
		case r.kind == "chart":
			b := r.buttons[0]
			w := targetButton(b.label, "target-grade", b.action)
			w.SetFocusable(true)
			w.AddCSSClass("history-bar")
			if b.active {
				w.AddCSSClass("active")
			}
			content := gtk.NewBox(gtk.OrientationHorizontal, 10)
			title := label(r.label, "target-button-label")
			title.SetSizeRequest(120, -1)
			content.Append(title)
			scale := gtk.NewProgressBar()
			scale.SetFraction(r.fraction)
			scale.SetVAlign(gtk.AlignCenter)
			scale.SetHExpand(true)
			content.Append(scale)
			amount := label(r.value, "target-amount")
			amount.SetXAlign(1)
			amount.SetSizeRequest(112, -1)
			content.Append(amount)
			w.SetChild(content)
			box.Append(w)
		case len(r.buttons) > 0:
			bar := gtk.NewBox(gtk.OrientationHorizontal, 6)
			for i, b := range r.buttons {
				w := targetButton(b.label, "target-grade", b.action)
				title := wrapped(b.label, "target-button-label")
				title.SetXAlign(.5)
				w.SetChild(title)
				w.SetFocusable(true)
				w.SetHExpand(r.kind != "sections" || primarySection(b.label))
				if r.kind == "primary" && i == 0 {
					w.AddCSSClass("desk-primary")
				}
				if b.active {
					w.AddCSSClass("active")
				}
				bar.Append(w)
			}
			box.Append(bar)
		case r.edit != nil:
			box.Append(wrapped(r.label, "target-caption"))
			e := gtk.NewEntry()
			e.AddCSSClass("target-search")
			e.SetPlaceholderText(r.hint)
			e.SetText(r.value)
			if r.submit != nil {
				e.ConnectActivate(r.submit)
			}
			page := o.deskPage
			if r.label == "Search settings" && o.vm.desk.settings.focusSearch {
				o.vm.desk.settings.focusSearch = false
				o.restoreEntry = e
			}
			if o.editFocus[page] == r.label {
				o.restoreEntry = e
			}
			e.ConnectChanged(func() { o.editFocus[page] = r.label })
			if r.label == "Search settings" {
				e.ConnectActivate(o.vm.openMatchedSetting)
				// Finish the edit before replacing the focused entry.
				e.ConnectChanged(func() {
					q := e.Text()
					o.vm.post(func() {
						s := &o.vm.desk.settings
						if s.tab == "Setup" && s.query == q && o.vm.renderPage() == "Display" {
							o.vm.redraw()
						}
					})
				})
			}
			if o.vm.desk.page == "Sandbox" && o.vm.desk.tree.trials != nil {
				changed := wrapped("Inputs changed. Run again to update the results.", "target-warning")
				changed.SetVisible(false)
				e.ConnectChanged(func() { r.edit(e.Text()); changed.SetVisible(e.Text() != r.value) })
				box.Append(changed)
			} else {
				e.ConnectChanged(func() { r.edit(e.Text()) })
			}
			box.Append(e)
		case r.kind == "callout":
			box.Append(wrapped(r.label, "desk-callout"))
		case r.kind == "title":
			box.Append(wrapped(r.label, "target-head"))
		case r.kind == "warning":
			box.Append(wrapped(r.label, "target-warning"))
		case r.kind == "note" || r.value == "":
			box.Append(wrapped(r.label, "target-caption"))
		default:
			box.Append(targetFact(r.label, r.value))
		}
	}
}
