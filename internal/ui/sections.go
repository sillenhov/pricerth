package ui

import (
	"fmt"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"slices"
	"strings"
	"time"
)

type deskSection struct {
	name  string
	pages []string
}

var deskSections = []deskSection{
	{"Price", []string{"Valuation", "Listings", "Filters", "Details", "Trends", profitPage}},
	{"Craft", []string{"Plan", "Sandbox", "Goals", "Compare", "Recreate", "Progress", "Crafts"}},
	{"Saved", []string{"Items", "Projects", "Watch"}},
}

func (vm *viewModel) currentPanel() string { return vm.desk.page }
func (vm *viewModel) goPanel(name string)  { vm.changePage(name) }

func primarySection(s string) bool { return s == "Price" || s == "Craft" || s == "Saved" }

func (vm *viewModel) sectionNav(rows []formRow) []formRow {
	pages := vm.deskPages()
	var top, bar, extra []formButton
	for _, g := range deskSections {
		if vm.home && g.name == "Price" {
			continue
		}
		var shown []string
		for _, name := range g.pages {
			if slices.Contains(pages, name) {
				shown = append(shown, name)
			}
		}
		if len(shown) == 0 {
			continue
		}
		active := slices.Contains(shown, vm.currentPanel())
		if vm.home && g.name == "Saved" && vm.currentPanel() == "Trends" {
			active = true
			shown = append(shown, "Trends")
		}
		dest := vm.desk.nav.last[g.name]
		if active {
			dest = vm.currentPanel()
		} else if !slices.Contains(shown, dest) {
			dest = shown[0]
		}
		top = append(top, formButton{g.name, func() { vm.goPanel(dest) }, active})
		if active {
			for _, name := range shown {
				if name == "Trends" && vm.home {
					continue
				}
				title := vm.pageTitle(name)
				if name == "Sandbox" {
					title = "Simulate"
				}
				if name == "Valuation" {
					title = "Overview"
				}
				b := formButton{title, func() { vm.goPanel(name) }, vm.currentPanel() == name}
				if g.name == "Craft" && (name == "Goals" || name == "Compare" || name == "Crafts" || name == "Recreate" || name == "Progress" && vm.sessions.current == nil) {
					if name == "Crafts" {
						b.label = "Advice"
					}
					extra = append(extra, b)
					continue
				}
				bar = append(bar, b)
			}
		}
	}
	if !vm.practice && !vm.offerCopy {
		top = append(top, formButton{"Settings", vm.openSetup, vm.desk.page == "Display"})
	}
	if len(vm.desk.nav.previous) > 0 {
		top = append(top, button("Back", vm.back))
	}
	top = append(top, button("F1  Find", vm.toggleCommands))
	rows = append(rows, formRow{kind: "sections", buttons: top})
	if len(extra) > 0 {
		label := "More"
		for _, b := range extra {
			if b.active {
				label = b.label + " ▾"
			}
		}
		bar = append(bar, formButton{label, func() { vm.desk.nav.more = !vm.desk.nav.more; vm.redraw() }, vm.desk.nav.more || label != "More"})
	}
	if len(bar) > 1 {
		rows = append(rows, buttons(bar...))
	}
	if len(extra) > 0 && vm.desk.nav.more {
		rows = append(rows, buttons(extra...))
	}
	return rows
}
func (vm *viewModel) valuationRows() ([]formRow, []formRow) {
	a := vm.answer()
	left := []formRow{heading("Estimated value")}
	if a.Kind == answerPrice {
		left = append(left, callout(strings.TrimSpace(a.Qualifier+" "+a.Numeral+" "+a.UnitWord)))
	}
	for _, line := range []string{a.Title, a.Sentence, a.Hint, a.Meaning, a.MeaningNext, a.OwnListing, a.Bound} {
		if line != "" {
			left = append(left, hint(line))
		}
	}
	if a.Trust.Show {
		left = append(left, heading(a.Trust.Text), hint(a.Trust.Reason))
	}
	for _, line := range a.Cautions {
		left = append(left, warning(line))
	}
	if title, verdict := vm.priceAdvice(); title != "" {
		if verdict != "" {
			left = append(left, callout(verdict))
		}
		left = append(left, primary(title, func() { vm.goPanel("Crafts") }))
	}
	right := vm.priceBrief(a)
	if vm.offerCopy {
		return append(left, buttons(button("Simulate", func() { vm.goPanel("Sandbox") }), button("Plan", func() { vm.goPanel("Plan") }))), right
	}
	if vm.practice {
		left = append(left, heading("Try a price check"), hint("Require 37% Lightning Resistance in Filters. Preview the change, then use the new result or return to the original."), primary("Compare searches", func() { vm.goPanel("Filters") }))
		right = append(right, heading("Try a craft"), hint("Choose Load Tiara example in Plan. Compare Current and Target, then try the first step in Simulate. Undo a roll or use Edit mods to set an exact value."), primary("Plan a craft", func() { vm.goPanel("Plan") }))
		return left, right
	}
	if vm.res != nil && vm.mine() != nil {
		c := price.Capacity(vm.mine())
		if c.Known && vm.canCraft() {
			left = append(left, fact("Available now", fmt.Sprintf("%d open prefixes · %d open suffixes", c.Prefixes, c.Suffixes)))
			if room := preparationSpace(c); room != "" {
				left = append(left, hint(room))
			}
			for _, p := range vm.res.SlotPremiums() {
				left = append(left, fact(p.Side+" vs full · median asks", vm.targetCost(p.OpenAsk)+" vs "+vm.targetCost(p.ClosedAsk)), hint(fmt.Sprintf("%d open and %d full from different sellers. Already reflected in comparable asks.", p.With, p.Without)))
			}
			if vm.targets {
				left = append(left, buttons(button("Simulate", func() { vm.goPanel("Sandbox") }), button("Plan", func() { vm.goPanel("Plan") })))
			}
		}
	}
	if vm.item != nil && vm.mine() != nil && vm.mine().SlotsKnown {
		left = append(left, buttons(button("Find similar flips", func() { vm.initializeFinder(); vm.desk.finder.quick.manual = true; vm.goPanel(profitPage) })))
	}
	right = append(right, vm.recentPrices()...)
	for _, line := range a.Evidence {
		right = append(right, hint(line))
	}
	if vm.filters.original != nil {
		left = append(left, primary("Compare searches", func() { vm.goPanel("Filters") }))
	}
	if vm.res != nil {
		if s := vm.res.Suggestions; s != nil {
			left = append(left, heading("Suggested asks"), fact("Quick listing", vm.estimateText(s.Quick)), fact("Patient listing", vm.estimateText(s.Patient)), hint("These are starting prices. Only you can confirm a sale."))
		}
		if vm.filters.original != nil && vm.filters.original != vm.res {
			left = append(left, vm.searchSummary("Original search", vm.filters.original)...)
		}
	}
	return left, right
}

type commandSearch struct {
	tool                     string
	active, popup, submitted bool
	query                    string
	index                    int
}

func (vm *viewModel) toggleCommands() {
	vm.cancelKeyTest()
	d := &vm.desk
	if d.find.active {
		popup := d.find.popup
		d.find = commandSearch{}
		if d.pendingOpen {
			d.pendingOpen = false
			vm.redraw()
		} else if popup {
			vm.toggleWorkspace()
		} else {
			vm.redraw()
		}
		return
	}
	if vm.res == nil && !vm.home {
		if !vm.Done && vm.item != nil {
			d.pendingOpen = true
			d.find = commandSearch{active: true, popup: true}
			vm.redraw()
		}
		return
	}
	d.find = commandSearch{active: true, popup: !d.open}
	if !d.open {
		vm.toggleWorkspace()
	} else {
		vm.redraw()
	}
}
func (vm *viewModel) detachPanel() {
	d := &vm.desk
	w := project.WorkItem{ID: project.WorkKey(vm.leagueName(), vm.item), League: vm.leagueName(), Item: vm.item, Page: d.page}
	vm.toggleCommands()
	d.items.open(w)
}

// A provisional estimate has no planner, saved draft or final set of
// commands. Keep the keystrokes and resolve navigation on the final result.
func (vm *viewModel) finishNavigation() {
	d := &vm.desk
	if !d.pendingOpen {
		return
	}
	d.pendingOpen = false
	if vm.res == nil {
		d.find = commandSearch{}
		return
	}
	vm.toggleWorkspace()
	submitted := d.find.submitted
	d.find.submitted = false
	if submitted {
		// Only navigate to a unique page. Leave ambiguous queries and
		// actions such as detaching a window for the user to confirm.
		if pages := vm.filterCommands(vm.pageCommands()); len(pages) == 1 && len(vm.commands()) == 1 {
			pages[0].action()
		}
	}
}

func (vm *viewModel) pageCommands() []formButton {
	var list []formButton
	for _, name := range vm.deskPages() {
		label := vm.pageTitle(name)
		if name == "Sandbox" {
			label += " · Sandbox"
		}
		for _, p := range itemPanels {
			if name == p.page {
				label += " · " + p.title
			}
		}
		for _, g := range deskSections {
			if slices.Contains(g.pages, name) && label != g.name {
				label = g.name + "   /   " + label
			}
		}
		list = append(list, button(label, func() { vm.goPanel(name) }))
	}
	return list
}
func (vm *viewModel) commands() []formButton {
	d := &vm.desk
	list := vm.pageCommands()
	if vm.practice || vm.offerCopy {
		return vm.filterCommands(list)
	}
	if vm.priceKey != nil {
		list = append(list, button("Setup · test price shortcut", vm.openSetup))
	}
	if vm.desk.items.open != nil {
		list = append(list, button("Offline practice · Tiara", func() { vm.desk.find = commandSearch{}; vm.redraw(); vm.practiceButton().action() }))
	}
	list = append(list, button("Activity · jobs and alerts", func() { vm.tools("Activity") }), button("Layout · size and position", func() { vm.tools("Layout") }), button("Back", vm.back))
	if !d.noHistory && vm.sessions.store.Dir != "" {
		list = append(list, button("Backup and restore", func() { vm.openTransfer() }), button("Notification rules and quiet hours", func() { d.settings = settingsView{tab: "Data"}; vm.goPanel("Display"); vm.openNotificationRules() }))
	}
	if !vm.home && d.items.open != nil && vm.item != nil && d.page != "Companion" {
		list = append(list, button("Detach "+pageLabel(d.page)+" in a pinned copy", vm.detachPanel))
	}
	return vm.filterCommands(list)
}

func (vm *viewModel) filterCommands(list []formButton) []formButton {
	terms := strings.Fields(strings.ToLower(vm.desk.find.query))
	return slices.DeleteFunc(list, func(b formButton) bool {
		return slices.ContainsFunc(terms, func(s string) bool { return !strings.Contains(strings.ToLower(b.label), s) })
	})
}

// Command search never writes to the planner's search box or starts a job.
func (vm *viewModel) commandKey(k rune) bool {
	d := &vm.desk
	f := &d.find
	if f.tool != "" && k != 27 {
		return false
	}
	if !f.active {
		return false
	}
	if d.pendingOpen {
		switch k {
		case 13:
			f.submitted = strings.TrimSpace(f.query) != ""
			vm.redraw()
			return true
		case -1, -2:
			return true
		default:
			f.submitted = false
		}
	}
	switch k {
	case 27:
		vm.toggleCommands()
		return true
	case 13:
		list := vm.commands()
		if f.index < len(list) {
			list[f.index].action()
		}
		return true
	case -1, -2:
		if n := len(vm.commands()); n > 0 {
			delta := 1
			if k == -1 {
				delta = -1
			}
			f.index = (f.index + delta + n) % n
		}
	case 8:
		if len(f.query) > 0 {
			f.query = f.query[:len(f.query)-1]
		}
		f.index = 0
	default:
		if k < 32 || k > 126 {
			return false
		}
		if len(f.query) < 72 {
			f.query += strings.ToLower(string(k))
			f.index = 0
		}
	}
	vm.redraw()
	return true
}
func (vm *viewModel) commandRows() ([]formRow, []formRow) {
	f := &vm.desk.find
	list := vm.commands()
	label := "Type to search…"
	if f.query != "" {
		label = f.query + "▏"
	}
	left := []formRow{callout(label), hint("↑ ↓ choose    Enter open    Esc return")}
	if len(list) == 0 {
		left = append(left, hint("No matching commands. Try a shorter word."))
	}
	start := f.index / 7 * 7
	for i := start; i < min(start+7, len(list)); i++ {
		b := list[i]
		b.active = i == f.index
		left = append(left, buttons(b))
	}
	if len(list) > 7 {
		left = append(left, hint(fmt.Sprintf("%d–%d of %d", start+1, min(start+7, len(list)), len(list))), buttons(button("Previous", func() { f.index = max(0, start-7); vm.redraw() }), button("Next", func() { f.index = (start + 7) % len(list); vm.redraw() })))
	}
	if vm.practice {
		return left, []formRow{heading("Offline practice"), hint("Choose a page with the arrow keys and press Enter. Press Esc to go back."), fact("See example prices", "Valuation"), fact("Require a roll", "Filters"), fact("Choose a new modifier", "Plan"), fact("Simulate a step", "Simulate")}
	}
	return left, vm.activityRows()
}
func (vm *viewModel) activityRows() []formRow {
	return append(append(vm.layoutRows(), vm.runningRows()...), vm.alertRows()...)
}
func (vm *viewModel) runningRows() []formRow {
	rows := []formRow{heading("Running calculations")}
	windows := []*viewModel{vm}
	for w := range vm.links {
		if w != vm {
			windows = append(windows, w)
		}
	}
	n := 0
	for _, w := range windows {
		name := w.currentPanel()
		if w.item != nil {
			name = w.item.BaseType + " · " + name
		}
		if w.desk.job != "" {
			name = strings.TrimSuffix(name, w.currentPanel()) + w.desk.jobPage
			id := w.desk.serial
			rows = append(rows, hint(name), buttons(button("Cancel · "+w.desk.job, func() {
				if w != vm && vm.links[w] == nil {
					return
				}
				if id == w.desk.serial {
					w.cancelJob()
					w.redraw()
				}
				if w != vm {
					vm.redraw()
				}
			})))
			n++
		}
		if w.target.solving && w.stopPlan != nil {
			id := w.target.generation
			rows = append(rows, hint(name), buttons(button("Cancel planner search", func() {
				if w != vm && vm.links[w] == nil {
					return
				}
				if w.target.generation == id && w.target.solving {
					w.stopPlan()
					w.target.generation++
					w.target.solving = false
					w.target.problem = "Search cancelled. Change a goal to recalculate."
					w.redraw()
				}
				if w != vm {
					vm.redraw()
				}
			})))
			n++
		}
	}
	if n == 0 {
		rows = append(rows, hint("No active calculations."))
	}
	return rows
}
func (vm *viewModel) alertRows() []formRow {
	var rows []formRow
	if vm.desk.noHistory || vm.sessions.store.Dir == "" {
		return []formRow{hint("Notifications require local history.")}
	}
	rows = append(rows, heading("Unread notifications"), buttons(button("Notification settings", func() {
		vm.desk.settings = settingsView{tab: "Data"}
		vm.goPanel("Display")
		vm.openNotificationRules()
	}), button("Refresh", vm.redraw)))
	l, e := vm.sessions.store.Watches()
	if e != nil {
		return append(rows, warning(e.Error()))
	}
	if vm.desk.problem != "" {
		rows = append(rows, warning(vm.desk.problem))
	}
	groups := project.GroupAlerts(l.Rules, time.Now())
	for _, g := range groups {
		w := g[0]
		title := alertKind(w) + " · " + w.Name
		if len(g) > 1 {
			title += " · " + count(len(g)) + " alerts"
		}
		actions := []formButton{vm.openAlertButton(w)}
		if b, ok := vm.watchItemButton(w); ok {
			actions = append(actions, b)
		}
		rows = append(rows, heading(title), fact(w.League+" · "+watchTime(w.Alert), sessionAmount(w.Alert.Price)), buttons(actions...), buttons(vm.snoozeButton(g), button("Dismiss", func() { vm.reviewAlerts(g, time.Time{}) })))
	}
	if len(groups) == 0 {
		rows = append(rows, hint("All caught up."))
	}
	return rows
}
