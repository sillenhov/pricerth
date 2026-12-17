package ui

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

type workbench struct {
	review                                               *project.WatchOrigin
	asks                                                 [2]float64
	enabled, preview, loaded, blocked, onlyStars, edited bool
	open                                                 func(project.WorkItem)
	entry                                                project.WorkItem
	search, query, selected, compare, remove, problem    string
}

func (vm *viewModel) readDraft() {
	v := &vm.desk.items
	if v.review != nil || v.asks[0] > 0 || v.loaded || !v.enabled || vm.item == nil || vm.res == nil || vm.leagueName() == "" {
		return
	}
	v.loaded = true
	list, err := vm.sessions.store.Items()
	if err != nil {
		v.problem, v.blocked = err.Error(), true
		return
	}
	id := project.WorkKey(vm.leagueName(), vm.item)
	for _, w := range list {
		if w.ID == id {
			v.entry = w
			break
		}
	}
	v.entry.ID, v.entry.Item, v.entry.League = id, vm.item, vm.leagueName()
	v.entry.Checked = time.Now().UTC()
	v.entry.Quote = vm.res.Headline
	if v.entry.Draft != nil && (!vm.targets || !vm.canCraft()) {
		vm.restoreDraft()
	}
}

func (vm *viewModel) restoreDraft() {
	vm.readDraft()
	v := &vm.desk.items
	p := v.entry.Draft
	if p == nil || v.blocked || vm.sessions.current != nil {
		return
	}
	if p.Patch != craft.RulesPatch {
		v.problem, v.blocked = "Draft from another patch. Review it in Items.", true
		return
	}
	if err := vm.stagePreset(*p); err != nil {
		v.problem, v.blocked = "Draft kept. "+err.Error(), true
		return
	}
	vm.sessions.notice = "Restored local draft. Review the goals before spending."
}

// The UI thread owns both the draft and the last successful revision.
// Quick checks never write an item. Opening a second copy cannot wipe a
// draft while that window's modifier catalogue is still loading.
func (vm *viewModel) saveDraft() {
	d := &vm.desk
	v := &d.items
	if v.review != nil || v.asks[0] > 0 || !v.enabled || v.blocked || vm.home || vm.item == nil || vm.res == nil || !vm.Done || vm.leagueName() == "" {
		return
	}
	if !vm.pinned && !d.open && vm.target.selectedCount() == 0 && !v.edited {
		return
	}
	vm.readDraft()
	if v.blocked {
		return
	}
	w := v.entry
	if d.open && d.page != "" && d.page != "Items" {
		w.Page = d.page
	}
	if w.Page == "" {
		w.Page = "Plan"
	}
	if vm.sessions.current == nil && (!vm.targets || !vm.canCraft() || vm.target.backend != nil) {
		p := project.Preset{Name: "Draft", League: w.League, Patch: craft.RulesPatch, Class: vm.item.Class, Base: vm.item.BaseType, Costs: d.econ, Goals: vm.target.goalsCopy()}
		p.Goals.LockedRolls = nil
		for _, c := range vm.filters.draft {
			if customized(c) {
				p.Filters = append(p.Filters, c)
			}
		}
		w.Draft = nil
		if goalsSize(p.Goals) > 0 || len(p.Filters) > 0 || d.replacement != "" || d.finished != "" || d.base != "" {
			w.Draft = &p
		}
	}
	if v.edited && v.entry.Page == w.Page && reflect.DeepEqual(w.Draft, v.entry.Draft) {
		return
	}
	updated, err := vm.sessions.store.SaveItem(w)
	if err != nil {
		v.problem, v.blocked = err.Error(), true
		return
	}
	v.entry, v.edited = updated, true
}

func (vm *viewModel) itemsRows() ([]formRow, []formRow) {
	v := &vm.desk.items
	list, err := vm.sessions.store.Items()
	if err != nil {
		return []formRow{warning(err.Error())}, []formRow{hint("Check your projects folder.")}
	}
	if v.compare != "" {
		var a, b *project.WorkItem
		for i, x := range list {
			if x.ID == v.selected {
				a = &list[i]
			}
			if x.ID == v.compare {
				b = &list[i]
			}
		}
		if a != nil && b != nil {
			l := []formRow{buttons(button("Back to items", func() { v.compare = ""; vm.redraw() }))}
			r := []formRow{buttons(button("Swap sides", func() { v.compare, v.selected = v.selected, v.compare; vm.redraw() }))}
			return append(l, itemDetails(*a, b)...), append(r, itemDetails(*b, a)...)
		}
		v.compare = ""
	}
	l := []formRow{buttons(button("Inventory & wealth", func() { vm.openInventory(project.Holding{}) })), heading("Saved items"), hint("Pin with F2 or expand with F3 to keep a local copy. Draft goals and applied budgets return on the same rolls."),
		field("Find items", &v.search, "Name, league, base or modifier"),
		buttons(button("Search", func() { v.query = strings.ToLower(strings.TrimSpace(v.search)); vm.redraw() }),
			formButton{"Favorites", func() { v.onlyStars = !v.onlyStars; vm.redraw() }, v.onlyStars},
			button("Show all", func() { v.onlyStars = false; v.query, v.search = "", ""; vm.redraw() }))}
	if vm.windows != nil {
		l = append(l, vm.windows()...)
	}
	if !vm.home && !v.enabled {
		l = append(l, warning("History is off. This check stays in memory."))
	}
	var found []project.WorkItem
	for _, x := range list {
		if v.onlyStars && !x.Favorite {
			continue
		}
		text := x.League + " " + x.Item.DisplayName() + " " + x.Item.BaseType + " " + x.Item.Class
		for _, m := range x.Item.Mods {
			text += " " + m.Text
		}
		if strings.Contains(strings.ToLower(text), v.query) {
			found = append(found, x)
		}
	}
	slices.SortStableFunc(found, func(a, b project.WorkItem) int {
		if a.Favorite == b.Favorite {
			return 0
		}
		if a.Favorite {
			return -1
		}
		return 1
	})
	if len(found) == 0 {
		return l, []formRow{hint("No saved items match. Quick checks stay private unless pinned, expanded or edited.")}
	}
	if !slices.ContainsFunc(found, func(x project.WorkItem) bool { return x.ID == v.selected }) {
		v.selected = found[0].ID
	}
	var right []formRow
	for _, x := range found {
		label := x.Item.DisplayName()
		if x.Favorite {
			label = "★ " + label
		}
		if x.Draft != nil {
			label += " · Draft"
		}
		active := x.ID == v.selected
		bs := []formButton{{label, func() { v.selected = x.ID; v.remove = ""; vm.redraw() }, active}}
		if !active {
			bs = append(bs, button("Compare", func() { v.compare = x.ID; vm.redraw() }))
		}
		l = append(l, buttons(bs...))
		if !active {
			continue
		}
		star := "Favorite"
		if x.Favorite {
			star = "Unfavorite"
		}
		change := func(remove bool) {
			if err := vm.sessions.store.EditItem(x, remove); err != nil {
				vm.desk.problem = err.Error()
			} else if remove && x.ID == v.entry.ID {
				v.blocked = true
			}
			v.remove = ""
			vm.redraw()
		}
		if v.open != nil {
			open := vm.openItemButton(x)
			right = append(right, buttons(open, button("Price trends", func() { vm.desk.trend.selected = x.ID; vm.desk.trend.tab = "Estimate"; vm.changePage("Trends") })))
		}
		right = append(right, buttons(button(star, func() { change(false) }), button("Remove…", func() { v.remove = x.ID; vm.redraw() })))
		if v.remove == x.ID {
			right = append(right, warning("Delete this draft and item? Tracked projects stay saved."), buttons(button("Delete item", func() { change(true) }), button("Cancel", func() { v.remove = ""; vm.redraw() })))
		}
		right = append(right, buttons(button("Add to inventory", func() { vm.openInventory(holdingFor(x.League, x.Item)) })))
		right = append(right, itemDetails(x, nil)...)
	}
	return l, right
}

func itemDetails(w project.WorkItem, vs *project.WorkItem) []formRow {
	it := w.Item
	rows := []formRow{heading(it.DisplayName()), hint(fmt.Sprintf("%s · %s · level %d", w.League, it.BaseType, it.ItemLevel))}
	if !w.Quote.IsZero() {
		rows = append(rows, fact("Estimate · "+w.Checked.Local().Format("2 Jan 15:04"), w.Quote.String()))
	}
	if p := w.Draft; p != nil {
		rows = append(rows, fact("Saved goals", count(goalsSize(p.Goals))), fact("Filter changes", count(len(p.Filters))))
		if p.Costs.Budget > 0 {
			rows = append(rows, fact("Budget", sessionAmount(p.Costs.Budget)))
		}
	}
	for _, k := range slices.Sorted(maps.Keys(it.Properties)) {
		n := it.Properties[k]
		value := decimal(n)
		if vs != nil {
			if b, ok := vs.Item.Properties[k]; ok && b != n {
				value += fmt.Sprintf("  (%+g)", n-b)
			}
		}
		rows = append(rows, fact(k, value))
	}
	for _, m := range it.Mods {
		text := m.Text
		if m.Tier > 0 {
			text = "T" + count(m.Tier) + " · " + text
		}
		rows = append(rows, hint(text))
	}
	return rows
}

func (vm *viewModel) openItemButton(x project.WorkItem) formButton {
	v := &vm.desk.items
	open := button("Reopen and reprice", func() { v.open(x) })
	for other, focus := range vm.links {
		if other != vm && other.desk.items.entry.ID == x.ID {
			open = button("Switch to open item", func() {
				if _, ok := vm.links[other]; ok {
					focus()
				} else {
					vm.redraw()
				}
			})
			break
		}
	}
	return open
}
