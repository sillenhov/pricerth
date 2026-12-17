package ui

import (
	"fmt"
	"slices"
	"time"

	"pricerth/internal/project"
)

type dashboardPrefs struct {
	Compact                                               bool
	Pins                                                  [5]string
	HideSaved, HideWatch, HideWealth, HideSteps, HideHelp bool
}

var basePages = [5]string{"Plan", "Decide", "Items", "Watch", "Trends"}

func (p dashboardPrefs) pins() [5]string {
	if p.Pins == [5]string{} {
		return basePages
	}
	return p.Pins
}

func (vm *viewModel) dashboardRows(head []formRow) ([]formRow, []formRow) {
	d := &vm.desk
	p := &d.prefs.Dashboard
	left := append(head, heading("Home dashboard"), hint("Choose what appears on Home. Hiding a section keeps its data and alerts. Changes save immediately."))
	for _, x := range []struct {
		name   string
		hidden *bool
	}{
		{"Saved item counts", &p.HideSaved}, {"Watch summary", &p.HideWatch}, {"Inventory totals", &p.HideWealth}, {"Project step history", &p.HideSteps}, {"Shortcut tips", &p.HideHelp},
	} {
		state := "Shown"
		if *x.hidden {
			state = "Hidden"
		}
		left = append(left, buttons(formButton{x.name + " · " + state, func() { *x.hidden = !*x.hidden; vm.saveDisplay() }, !*x.hidden}))
	}
	left = append(left, buttons(button("Reset dashboard", func() { *p = dashboardPrefs{}; d.allPages = false; vm.saveDisplay() })))
	if vm.home {
		left = append(left, primary("View dashboard", func() { vm.changePage("Projects") }))
	}
	choose := func(compact bool) func() { return func() { p.Compact = compact; d.allPages = false; vm.saveDisplay() } }
	right := []formRow{heading("Item workspace navigation"), buttons(formButton{"All pages", choose(false), !p.Compact}, formButton{"Compact", choose(true), p.Compact}),
		hint("Compact shows your five shortcuts, the current page and Settings. More pages opens the full list. F4–F6 still work.")}
	presets := []struct {
		name  string
		pages [5]string
	}{
		{"Trade", [5]string{"Decide", "Evidence", "Opportunities", "Watch", "Trends"}},
		{"Craft", [5]string{"Plan", "Goals", "Compare", "Progress", "Sandbox"}},
		{"My gear", [5]string{"Items", "Character", "Recreate", "Projects", "Watch"}},
	}
	var set []formButton
	for _, preset := range presets {
		set = append(set, formButton{preset.name, func() { p.Pins = preset.pages; choose(true)() }, p.pins() == preset.pages && p.Compact})
	}
	right = append(right, buttons(set...), heading("Choose pages"), hint("Select up to five. Only pages available for the checked item will appear."))
	pins := p.pins()
	for group := range slices.Chunk(itemPages(true), 3) {
		var bs []formButton
		for _, page := range group {
			if page == "Display" {
				continue
			}
			i := slices.Index(pins[:], page)
			title := pageLabel(page)
			if i >= 0 {
				title = fmt.Sprintf("%d · %s", i+1, title)
			}
			bs = append(bs, formButton{title, func() {
				next := p.pins()
				d.problem = ""
				if i >= 0 {
					copy(next[i:], next[i+1:])
					next[len(next)-1] = ""
					if next[0] == "" {
						d.problem = "Keep at least one shortcut."
						vm.redraw()
						return
					}
				} else if free := slices.Index(next[:], ""); free >= 0 {
					next[free] = page
				} else {
					d.problem = "Remove a shortcut before adding another."
					vm.redraw()
					return
				}
				p.Pins = next
				choose(true)()
			}, i >= 0})
		}
		if len(bs) > 0 {
			right = append(right, buttons(bs...))
		}
	}
	return left, right
}

func (vm *viewModel) workspaceTabs() []formButton {
	d := &vm.desk
	pages := vm.deskPages()
	compact := !vm.home && d.prefs.Dashboard.Compact
	if compact && !d.allPages {
		var shown []string
		for _, page := range d.prefs.Dashboard.pins() {
			if page != "Display" && slices.Contains(pages, page) && !slices.Contains(shown, page) {
				shown = append(shown, page)
			}
		}
		if d.page != "Display" && slices.Contains(pages, d.page) && !slices.Contains(shown, d.page) {
			shown = append(shown, d.page)
		}
		pages = append(shown, "Display")
	}
	var tabs []formButton
	for _, page := range pages {
		tabs = append(tabs, formButton{vm.pageTitle(page), func() { vm.goPanel(page) }, page == vm.currentPanel()})
	}
	if compact {
		name := "More pages"
		if d.allPages {
			name = "Fewer pages"
		}
		tabs = append(tabs, button(name, func() { d.allPages = !d.allPages; vm.redraw() }))
	}
	return tabs
}

func (vm *viewModel) dashboardBalances() []formRow {
	lib, err := vm.sessions.store.LoadLibrary()
	if err != nil {
		return []formRow{warning(err.Error())}
	}
	var leagues []string
	for _, h := range lib.Owned {
		if !slices.Contains(leagues, h.League) {
			leagues = append(leagues, h.League)
		}
	}
	for _, s := range lib.Sales {
		if !slices.Contains(leagues, s.League) {
			leagues = append(leagues, s.League)
		}
	}
	if len(leagues) == 0 {
		return nil
	}
	rows := []formRow{heading("Inventory by league")}
	for _, league := range leagues[:min(3, len(leagues))] {
		b := lib.Balance(league, time.Now())
		rows = append(rows, buttons(button(league+" · "+sessionAmount(b.Value)+" held", func() { vm.openInventory(project.Holding{League: league}) })),
			fact("Realized profit · known costs", fmt.Sprintf("%+.4g div", b.Profit)))
		if b.Unpriced+b.Old > 0 {
			rows = append(rows, warning(fmt.Sprintf("%d unpriced · %d older than a day", b.Unpriced, b.Old)))
		}
	}
	if len(leagues) > 3 {
		rows = append(rows, hint("Open Inventory & wealth for all leagues."))
	}
	return rows
}
