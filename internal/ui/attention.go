package ui

import (
	"fmt"
	"slices"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

func (vm *viewModel) reviewAlerts(g []project.Watch, until time.Time) {
	vm.afterWatch(vm.sessions.store.ReviewAlerts(g, until))
}

func (vm *viewModel) snoozeButton(g []project.Watch) formButton {
	return button("Snooze 1h", func() { vm.reviewAlerts(g, time.Now().Add(time.Hour)) })
}

func (vm *viewModel) watchItemButton(w project.Watch) (formButton, bool) {
	if w.Origin == nil || vm.desk.items.open == nil {
		return formButton{}, false
	}
	label := "Recheck saved item"
	if len(w.Origin.Filters) > 0 {
		label = "Review item & filters"
	}
	return button(label, func() {
		items, err := vm.sessions.store.Items()
		if err == nil {
			for _, x := range items {
				if x.ID == w.Origin.WorkID && x.League == w.League {
					x.Review = w.Origin
					x.Page = "Valuation"
					if len(w.Origin.Filters) > 0 {
						x.Page = "Filters"
					}
					vm.desk.items.open(x)
					return
				}
			}
		}
		vm.desk.problem = "Saved item unavailable. The watch still works."
		vm.redraw()
	}), true
}

// Reopening an alert stages its criteria. Only the player can submit a
// new filtered search. Never silently weaken a lock that no longer maps.
func (vm *viewModel) restoreWatchFilters() {
	o := vm.desk.items.review
	if o == nil || len(o.Filters) == 0 {
		return
	}
	s := &vm.filters
	league := vm.leagueName()
	if s.original != nil && s.original.League != "" {
		league = s.original.League
	}
	s.problem = "Could not restore every condition. Review the current modifiers."
	if vm.item == nil || project.WorkKey(league, vm.item) != o.WorkID {
		return
	}
	draft := slices.Clone(s.draft)
	for _, f := range o.Filters {
		i := slices.IndexFunc(s.rows, func(r price.FilterRow) bool { return r.ID == f.ID })
		if i < 0 || (s.rows[i].LockOnly && f.Weight != 1) {
			return
		}
		draft[i] = f
	}
	s.problem = ""
	s.draft = draft
}

func alertKind(w project.Watch) string {
	switch {
	case w.ProjectID != "":
		return "Project budget"
	case w.Offer != nil:
		return "Matching offer"
	case w.Upgrade:
		return "Upgrade"
	case w.SearchKey != "":
		return "Search price"
	default:
		return "Market price"
	}
}

func (vm *viewModel) openAlertButton(w project.Watch) formButton {
	name := "Open watch"
	if w.ProjectID != "" {
		name = "Open project"
	}
	return button(name, func() { vm.focusAlert(w.ID); vm.redraw() })
}

func (vm *viewModel) attentionRows(groups [][]project.Watch) []formRow {
	prefs := vm.desk.prefs.Dashboard
	if vm.desk.noHistory || vm.sessions.store.Dir == "" {
		return nil
	}
	var rows []formRow
	add := func(label, action string, fn func()) {
		if len(rows) < 8 {
			rows = append(rows, hint(label), buttons(button(action, fn)))
		}
	}
	if !prefs.HideSteps {
		for w := range vm.links {
			if w == vm || w.sessions.store.Dir != vm.sessions.store.Dir || (!w.sessions.review && !w.sessions.editing) || w.item == nil {
				continue
			}
			add("Awaiting confirmation · "+w.item.DisplayName(), "Review craft", func() {
				if focus := vm.links[w]; focus != nil {
					focus()
				} else {
					vm.redraw()
				}
			})
			break
		}
		for _, s := range vm.sessions.list {
			if s.Status != project.Active || s.Budget <= 0 || s.Next == "" {
				continue
			}
			spent, known := s.Spent()
			need := s.NextCost
			if s.Recipe != nil {
				need = max(need, s.Recipe.Reserve)
			}
			reason := "Cost unknown"
			if known && s.NextKnown {
				if need+spent <= s.Budget+1e-9 {
					continue
				}
				reason = "Over budget by " + sessionAmount(need+spent-s.Budget)
			}
			add(s.Name+" · "+reason, "Review budget", func() {
				vm.desk.projects.selected = s.ID
				vm.desk.projects.page = "Sessions"
				vm.changePage("Projects")
			})
			break
		}
	}
	if !prefs.HideWatch && len(groups) > 0 {
		w := groups[0][0]
		add(alertKind(w)+" · "+w.Name+" · "+sessionAmount(w.Alert.Price), fmt.Sprintf("Review alerts · %d", len(groups)), func() { vm.tools("Activity") })
	}
	if !prefs.HideWealth {
		lib, err := vm.sessions.store.LoadLibrary()
		if err == nil {
			var oldest project.Holding
			cutoff := time.Now().Add(-24 * time.Hour)
			for _, h := range lib.Owned {
				if h.Listing == nil || h.Quoted.After(cutoff) {
					continue
				}
				changes := h.Listing.Changes
				at := changes[len(changes)-1].At
				if at.Before(cutoff) {
					oldest, cutoff = h, at
				}
			}
			if oldest.Listing != nil {
				add("Stale listing · "+oldest.Name+" · "+oldest.League, "Review asking price", func() {
					vm.openInventory(oldest)
					if vm.desk.inventory.editing {
						vm.desk.inventory.logEdit = true
						vm.redraw()
					}
				})
			}
		}
	}
	if len(rows) > 0 {
		rows = append([]formRow{heading("Needs attention")}, rows...)
	}
	return rows
}
