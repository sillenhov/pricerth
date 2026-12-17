package ui

import (
	"path/filepath"

	"pricerth/config"
)

// HomeCheck opens the local project library without touching the game,
// clipboard or market. A checked item is required to resume spending.
func HomeCheck() Check {
	return Check{Home: true, Options: Options{ProjectDir: filepath.Join(filepath.Dir(config.Path()), "projects")}}
}

func (vm *viewModel) homeRows() ([]formRow, []formRow) {
	left := []formRow{heading("Saved projects"), hint("Use the price shortcut over an item in Path of Exile 2. Open Plan and select Track this craft to save your goals and budget.")}
	if list, err := vm.sessions.store.Watches(); err == nil {
		n := 0
		for _, w := range list.Rules {
			if w.Unread {
				n++
			}
		}
		if n > 0 {
			left = append([]formRow{primary("Review alerts · "+count(n), func() { vm.changePage("Watch") })}, left...)
		}
	}
	if xs, err := vm.sessions.store.Items(); err == nil && len(xs) > 0 {
		left = append([]formRow{buttons(button("Resume drafts and compare items · "+count(len(xs)), func() { vm.changePage("Items") }))}, left...)
	}
	if vm.windows != nil {
		if rows := vm.windows(); len(rows) > 0 {
			left = append([]formRow{heading("Open windows")}, append(rows, left...)...)
		}
	}
	left = append(left, buttons(button("Reload projects", func() { vm.readSessions(); vm.redraw() })))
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
			right = append(right, heading("Last planned step"), hint(s.Next))
		}
		right = append(right, hint("Check the item again to verify its current modifiers before continuing."), heading("Saved goals"))
		for _, id := range s.Goals.Keep {
			if roll := s.Goals.LockedRolls[id]; roll != "" {
				right = append(right, hint("Keep · "+roll))
			}
		}
		right = append(right, fact("Keep", count(len(s.Goals.Keep))), fact("Remove", count(len(s.Goals.Remove))), fact("Add", count(len(s.Goals.Add))))
		if len(s.History) > 0 {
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
	if len(right) == 0 {
		right = []formRow{heading("Your workspace"), hint("F3 keeps a project open while you check other items. F2 pins a compact check. Hide windows from the tray to get back to the game.")}
	}
	return left, right
}
