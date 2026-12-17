package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/character"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type roadView struct {
	open, remove          bool
	draft                 *project.Roadmap
	library               project.Library
	watches               project.Watchlist
	edit                  int
	price, budget, notice string
}

func (vm *viewModel) openRoad() {
	v := &vm.desk.deals.road
	lib, e := vm.sessions.store.LoadLibrary()
	if e != nil {
		vm.desk.problem = e.Error()
		vm.redraw()
		return
	}
	*v = roadView{open: true, library: lib, edit: -1}
	if v.watches, e = vm.sessions.store.Watches(); e != nil {
		v.notice = e.Error()
	}
	if r, ok := lib.Road(vm.leagueName()); ok {
		v.budget = decimal(r.Budget)
	}
	vm.changePage("Opportunities")
}
func (vm *viewModel) proposeRoad(r *scanReport, order []character.Swap, together bool) {
	if r == nil || r.source == nil || r.source.Item == nil {
		return
	}
	m := project.Roadmap{League: vm.leagueName(), Budget: r.budget, Profile: project.ProfileKey(r.profile), At: time.Now().UTC(), Together: together}
	for _, s := range order {
		c := r.entries[s.Key]
		step := project.UpgradeStep{Slot: s.Slot, Name: c.name, Cost: c.cost, Gear: gearFor(c, r.source.Item.Class).Gear, Craft: c.crafted}
		if !c.crafted && c.cost > 0 {
			if c.offer != nil {
				step.Offer = price.UpgradeRule(r.source.Item.Class, c.offer.Item)
			} else if c.item != nil && vm.summarize != nil {
				step.Offer = price.UpgradeRule(c.item.Class, vm.summarize(c.item))
			}
		}
		m.Steps = append(m.Steps, step)
	}
	vm.openRoad()
	v := &vm.desk.deals.road
	if v.open {
		v.draft = &m
		v.budget = decimal(m.Budget)
		vm.redraw()
	}
}
func (vm *viewModel) storeRoad(m project.Roadmap, remove bool) {
	v := &vm.desk.deals.road
	lib := v.library
	var e error
	if remove {
		lib = lib.WithoutRoad(m.League)
	} else {
		lib, e = lib.SaveRoad(m)
	}
	if e == nil {
		e = vm.sessions.store.SaveLibrary(&lib)
	}
	if e != nil {
		vm.desk.problem = e.Error()
		vm.redraw()
		return
	}
	vm.desk.projects.library = lib
	vm.openRoad()
}

func (vm *viewModel) roadRows() ([]formRow, []formRow) {
	v := &vm.desk.deals.road
	h := vm.characterView()
	m, exists := v.library.Road(vm.leagueName())
	left := []formRow{buttons(button("Back to offers", func() { v.open = false; vm.redraw() }), button("Reload roadmap", vm.openRoad)), heading("Upgrade roadmap · " + vm.leagueName())}
	if v.notice != "" {
		left = append(left, hint(v.notice))
	}
	if v.draft != nil {
		m = *v.draft
		label := "Confirm save"
		if exists {
			label = "Replace saved roadmap"
			left = append(left, warning("One roadmap per league. The saved plan remains until you replace it."))
		}
		left = append(left, buttons(button(label, func() { vm.storeRoad(m, false) }), button("Discard draft", vm.openRoad)))
	} else if !exists {
		return left, []formRow{hint("Analyze offers in Gear upgrades. Choose Save upgrade roadmap on a setup to review the order and budget.")}
	}
	p := m.Progress(h.profile)
	left = append(left, hint("The totals update from your Character profile. Mark completed steps after updating that equipment. No build export or seller details are saved."), fact("Already spent", vm.targetCost(p.Spent)), fact("Still needed", vm.targetCost(p.Remaining)))
	if m.Budget > 0 {
		left = append(left, fact("Total budget", vm.targetCost(m.Budget)))
		if n := m.Budget - p.Spent - p.Remaining; n < 0 {
			left = append(left, warning("Over budget by "+vm.targetCost(-n)))
		} else {
			left = append(left, fact("Left after upgrades", vm.targetCost(n)))
		}
	}
	if p.Changed {
		left = append(left, warning("Equipment or targets changed. Totals below use the current profile. Analyze offers again to rank alternatives."))
	}
	if len(p.Dropped) > 0 {
		left = append(left, warning("Would drop "+strings.Join(p.Dropped, ", ")))
	}
	before, after := p.Before.Totals(), p.After.Totals()
	for _, k := range character.Stats {
		if goal := h.profile.Goals[k]; goal > 0 {
			left = append(left, fact(k, fmt.Sprintf("%g → %g / %g", before[k], after[k], goal)))
		}
	}
	if v.draft == nil {
		left = append(left, field("Budget · div", &v.budget, "0 means no limit"), buttons(button("Update budget", func() {
			n, e := readAmount(v.budget)
			if e != nil {
				vm.desk.problem = e.Error()
				vm.redraw()
				return
			}
			m.Budget = n
			vm.storeRoad(m, false)
		})))
		if v.remove {
			left = append(left, buttons(button("Confirm removal", func() { vm.storeRoad(m, true) }), button("Cancel", func() { v.remove = false; vm.redraw() })))
		} else {
			left = append(left, buttons(button("Remove roadmap…", func() { v.remove = true; vm.redraw() })))
		}
	}
	right := []formRow{heading("Equip order"), hint("Watches use new checks and imports. Compare the actual rolls before buying. Linked watches remain in Watch when you remove a plan.")}
	if m.Together {
		right = append(right, warning("Equip together. A partial set may drop a required stat."))
	}
	for i, s := range m.Steps {
		kind := "Buy"
		if s.Craft {
			kind = "Craft"
		}
		if s.Done {
			kind = "Done"
		}
		right = append(right, heading(fmt.Sprintf("%d. %s · %s", i+1, kind, s.Slot)), fact(s.Name, vm.targetCost(s.Cost)))
		if h.held[s.Slot] && !s.Done {
			right = append(right, warning("Slot currently protected."))
		}
		if s.Craft {
			right = append(right, warning("One simulated outcome. Allow for misses and replacing the base."))
		}
		if v.draft != nil {
			continue
		}
		if v.edit == i {
			right = append(right, field("Cost · div", &v.price, "Paid or planned"), buttons(button("Save cost", func() {
				n, e := readAmount(v.price)
				if e != nil {
					vm.desk.problem = e.Error()
					vm.redraw()
					return
				}
				m.Steps[i].Cost = n
				if n == 0 {
					m.Steps[i].Offer = nil
				}
				vm.storeRoad(m, false)
			})))
		}
		toggle := "Mark complete"
		if s.Done {
			toggle = "Reopen"
		}
		right = append(right, buttons(button(toggle, func() { m.Steps[i].Done = !s.Done; vm.storeRoad(m, false) }), button("Edit cost", func() { v.edit = i; v.price = decimal(s.Cost); vm.redraw() })))
		if s.Done || s.Offer == nil {
			continue
		}
		var labels []string
		for _, req := range s.Offer.Required {
			labels = append(labels, req.Label)
		}
		right = append(right, hint("Watch "+s.Offer.Base+" · "+strings.Join(labels, " · ")))
		if point, ok := s.Quote(m.League, v.watches); ok {
			right = append(right, fact("Latest matching ask · "+point.At.Local().Format("2 Jan 15:04"), vm.targetCost(point.Price)))
			if time.Since(point.At) <= 24*time.Hour {
				right = append(right, buttons(button("Use latest ask", func() { m.Steps[i].Cost = point.Price; vm.storeRoad(m, false) })))
			} else {
				right = append(right, warning("Quote older than a day. Check new offers."))
			}
		}
		if slices.ContainsFunc(v.watches.Rules, func(w project.Watch) bool {
			return w.League == m.League && w.Offer != nil && w.Name == s.Offer.Base && sameWatch(s.Watch(m.League), w.WatchRule)
		}) {
			right = append(right, hint("Watch saved. Manage it in Watch."))
			continue
		}
		right = append(right, buttons(button("Watch at this price", func() {
			list, e := vm.sessions.store.AddWatch(s.Watch(m.League))
			if e == nil {
				v.watches = list
			}
			vm.afterWatch(list, e)
		})))
	}
	return left, right
}
func sameWatch(a, b project.WatchRule) bool {
	return a.Target == b.Target && a.Offer.Class == b.Offer.Class && a.Offer.Rarity == b.Offer.Rarity && a.Offer.Corrupted == b.Offer.Corrupted && slices.Equal(a.Offer.Required, b.Offer.Required)
}
