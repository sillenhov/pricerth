package ui

import (
	"fmt"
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
	{"Price", []string{"Valuation", "Listings", "Filters", "Evidence", "Details", "Trends", "Decide"}},
	{"Craft", []string{"Plan", "Crafts", "Progress", "Goals", "Compare", "Potential", "Sandbox", "Recreate"}},
	{"Character", []string{"Character", "Build goals"}},
	{"Market", []string{"Opportunities", "Watch", "Inventory"}},
	{"Library", []string{"Projects", "Items", "Queue", "Roll log"}},
}

func (vm *viewModel) currentPanel() string {
	if vm.desk.page == "Items" && vm.desk.inventory.open {
		return "Inventory"
	}
	return vm.desk.page
}
func (vm *viewModel) goPanel(name string) {
	vm.desk.find = commandSearch{}
	if name == "Inventory" && vm.desk.inventory.league == "" {
		vm.openInventory(project.Holding{})
		return
	}
	vm.changePage(name)
}
func (vm *viewModel) sectionNav(rows []formRow) []formRow {
	pages := vm.deskPages()
	var top, bar []formButton
	for _, g := range deskSections {
		var shown []string
		for _, name := range g.pages {
			if name == "Inventory" || slices.Contains(pages, name) {
				shown = append(shown, name)
			}
		}
		if len(shown) == 0 {
			continue
		}
		active := slices.Contains(shown, vm.currentPanel())
		dest := vm.desk.nav.last[g.name]
		if active {
			dest = vm.currentPanel()
		} else if !slices.Contains(shown, dest) {
			dest = shown[0]
		}
		top = append(top, formButton{g.name, func() { vm.goPanel(dest) }, active})
		if active && len(shown) > 1 {
			for _, name := range shown {
				if name != "Display" {
					bar = append(bar, formButton{pageLabel(name), func() { vm.goPanel(name) }, vm.currentPanel() == name})
				}
			}
		}
	}
	top = append(top, formButton{"Settings", func() { vm.goPanel("Display") }, vm.desk.page == "Display"})
	top = append(top, vm.headerActions()...)
	rows = append(rows, buttons(top...))
	if len(bar) > 0 {
		rows = append(rows, buttons(bar...))
	}
	return rows
}
func (vm *viewModel) valuationRows() ([]formRow, []formRow) {
	a := vm.answer()
	left := []formRow{heading("Estimated value")}
	if asks := vm.desk.items.asks; asks[0] > 0 {
		left = append(left, fact("Original ask", sessionAmount(asks[0])), fact("Last recorded ask", sessionAmount(asks[1])), hint("Compare this check with your listing. Record any change manually in Inventory."))
	}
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
	right := vm.priceBrief(a)
	if vm.practice {
		left = append(left, heading("Try a price check"), hint("Require 37% Lightning Resistance in Filters. Preview the change, then use the new result or return to the original."), primary("Compare searches", func() { vm.goPanel("Filters") }))
		right = append(right, heading("Try a craft"), hint("Keep the Energy Shield prefix. Search for maximum Life and add a tier. Review the first step, chance and maximum cost before trying the sandbox."), primary("Plan a craft", func() { vm.goPanel("Plan") }))
		return left, right
	}
	for _, line := range a.Evidence {
		right = append(right, hint(line))
	}
	right = append(right, buttons(button("Review evidence", func() { vm.goPanel("Evidence") }), button("Price history", func() { vm.goPanel("Trends") })))
	if vm.item != nil && len(vm.candidates()) > 0 {
		left = append(left, buttons(button("Compare offers in Build goals", func() { vm.goPanel("Build goals") })))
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
	if vm.practice {
		return vm.filterCommands(list)
	}
	if vm.priceKey != nil {
		list = append(list, button("Setup · test price shortcut", vm.openSetup))
	}
	if vm.desk.items.open != nil {
		list = append(list, button("Offline practice · Tiara", func() { vm.desk.find = commandSearch{}; vm.redraw(); vm.practiceButton().action() }))
	}
	list = append(list, button("Activity · jobs and alerts", func() { vm.tools("Activity") }), button("Layout · size and position", func() { vm.tools("Layout") }), button("Back", vm.back))
	list = append(list, button("Inventory and sales", func() { vm.goPanel("Inventory") }))
	if !d.noHistory && vm.sessions.store.Dir != "" {
		list = append(list, button("Backup and restore", func() { vm.openTransfer() }), button("Notification rules and quiet hours", func() { d.settings = settingsView{tab: "Data"}; vm.goPanel("Display"); vm.openNotificationRules() }))
	}
	if !vm.home && d.items.open != nil && vm.item != nil && d.page != "Companion" && vm.currentPanel() != "Inventory" {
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
		return left, []formRow{heading("Offline practice"), hint("Choose a page with the arrow keys and press Enter. Press Esc to go back."), fact("See example prices", "Valuation"), fact("Require a roll", "Filters"), fact("Choose a new modifier", "Plan"), fact("Simulate a step", "Sandbox")}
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
