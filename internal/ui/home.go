package ui

import (
	"path/filepath"
	"time"

	"pricerth/config"
	"pricerth/internal/project"
)

// HomeCheck opens the local project library without touching the game,
// clipboard or market. A checked item is required to resume spending.
func HomeCheck() Check {
	return Check{Home: true, Options: Options{ProjectDir: filepath.Join(filepath.Dir(config.Path()), "projects")}}
}

func (vm *viewModel) homeRows() ([]formRow, []formRow) {
	prefs := vm.desk.prefs.Dashboard
	left := []formRow{heading("Workspace overview")}
	items, err := vm.sessions.store.Items()
	if err != nil {
		left = append(left, warning(err.Error()))
	} else if !prefs.HideSaved {
		favorites, drafts := 0, 0
		for _, x := range items {
			if x.Favorite {
				favorites++
			}
			if x.Draft != nil {
				drafts++
			}
		}
		left = append(left, fact("Saved items", count(len(items))), fact("Drafts", count(drafts)), fact("Favorites", count(favorites)))
	}
	var groups [][]project.Watch
	if !prefs.HideWatch && !vm.desk.noHistory {
		if list, e := vm.sessions.store.Watches(); e == nil {
			groups = project.GroupAlerts(list.Rules, time.Now())
			left = append(left, fact("Market watches", count(len(list.Rules))))
		} else {
			left = append(left, warning(e.Error()))
		}
	}
	left = append(left, buttons(button("Browse items", func() { vm.desk.inventory.open = false; vm.changePage("Items") }), button("Manage watches", func() { vm.changePage("Watch") }), button("Inventory & wealth", func() { vm.openInventory(project.Holding{}) })))
	if !prefs.HideWealth {
		left = append(left, vm.dashboardBalances()...)
	}
	if vm.windows != nil {
		if rows := vm.windows(); len(rows) > 0 {
			left = append([]formRow{heading("Open windows")}, append(rows, left...)...)
		}
	}
	left = append(left, heading("Tracked crafts"))
	if len(vm.sessions.list) == 0 {
		left = append(left, hint("In Plan, choose Track this craft to save steps, spending and remaining budget."))
	}
	if vm.sessions.problem != "" {
		left = append(left, warning(vm.sessions.problem))
	}
	v := &vm.desk.projects
	var right []formRow
	for _, s := range vm.sessions.list {
		if s.Current == nil {
			continue
		}
		if v.selected == "" {
			v.selected = s.ID
		}
		active := s.ID == v.selected
		left = append(left, buttons(formButton{s.Name + " · " + s.Status + " · " + s.League, func() { v.selected = s.ID; vm.redraw() }, active}))
		if !active {
			continue
		}
		right = []formRow{heading(s.Current.DisplayName()), hint(s.League + " · " + s.Status)}
		right = append(right, spendingRows(s)...)
		if s.Next != "" {
			right = append(right, heading("Last planned step"), callout(s.Next))
			right = append(right, recipeRows(s)...)
		}
		if vm.desk.items.open != nil {
			key := project.WorkKey(s.League, s.Current)
			for _, x := range items {
				if x.ID == key {
					right = append(right, buttons(vm.openItemButton(x)))
					break
				}
			}
		}
		right = append(right, hint("Check the item again to verify its current modifiers before continuing."), heading("Saved goals"))
		for _, id := range s.Goals.Keep {
			if roll := s.Goals.LockedRolls[id]; roll != "" {
				right = append(right, hint("Keep · "+roll))
			}
		}
		right = append(right, fact("Keep", count(len(s.Goals.Keep))), fact("Remove", count(len(s.Goals.Remove))), fact("Add", count(len(s.Goals.Add))))
		if !prefs.HideSteps && len(s.History) > 0 {
			right = append(right, heading("Confirmed steps"))
			for i, step := range s.History {
				cost := "Cost unknown"
				if step.Known {
					cost = sessionAmount(step.Cost)
				}
				right = append(right, fact(count(i+1)+". "+step.Action, cost), hint(step.Change))
			}
		}
	}
	left = append(left, buttons(button("Reload projects", func() { vm.readSessions(); vm.redraw() }), button("Customize dashboard", func() { vm.desk.settings = settingsView{tab: "Dashboard"}; vm.changePage("Display") })))
	if len(right) == 0 {
		if len(items) > 0 {
			x := items[0]
			right = append(right, heading("Continue with your last item"), callout(x.Item.DisplayName()), fact("League", x.League), fact("Saved page", x.Page))
			if vm.desk.items.open != nil {
				b := vm.openItemButton(x)
				right = append(right, primary(b.label, b.action))
			}
		} else {
			right = append(right, heading("First price check"), callout("Hover over an item in the game and use your price shortcut."), hint("Open Listings to see comparable asks. Use Filters to require a roll or change its weight."))
		}
		if !prefs.HideHelp {
			right = append(right, heading("While checking an item"), fact("Pin or unpin the price popup", "F2"), fact("Open or close the workspace", "F3"), fact("Plan a craft", "P"), hint("Use Hide windows in the tray to return to the game. Your workspaces stay open."))
		}
	}
	if vm.desk.items.open != nil && !prefs.HideHelp {
		steps := []formRow{buttons(vm.practiceButton(), button("Shortcut setup", vm.openSetup))}
		if len(items) == 0 && len(vm.sessions.list) == 0 {
			right = append(steps, right...)
		} else {
			left = append(left, steps...)
		}
	}
	return left, append(vm.attentionRows(groups), right...)
}
