package ui

import (
	"fmt"
	"pricerth/internal/project"
	"slices"
	"time"
)

func investmentRows(x *project.Investment) []formRow {
	paid := "Unknown"
	if x.Known {
		paid = sessionAmount(x.Price)
	}
	out := []formRow{heading("Project costs · " + x.Base), fact("Purchase", paid), hint("Tracked since " + x.Purchased.Local().Format("2 Jan 2006 · 15:04"))}
	for i, e := range x.Steps {
		cost := "Unknown"
		if e.Known {
			cost = sessionAmount(e.Cost)
		}
		out = append(out, fact(fmt.Sprintf("%d. %s", i+1, e.Action), cost))
	}
	total, known := x.Cost()
	if known {
		return append(out, fact("Total invested", sessionAmount(total)))
	}
	return append(out, warning("At least "+sessionAmount(total)+" invested. Profit is unknown."))
}
func (vm *viewModel) investmentControls(s project.CraftSession) []formRow {
	v := &vm.desk.bench
	if s.ID == "" || vm.sessions.store.Dir == "" {
		return nil
	}
	if err := vm.loadLibrary(); err != nil {
		return []formRow{warning(err.Error())}
	}
	lib := vm.desk.projects.library
	h, sale := lib.Linked(s.ID)
	if sale != nil {
		out := []formRow{heading("Project sold"), fact("Received", sessionAmount(sale.Received))}
		if sale.SpentKnown {
			out = append(out, fact("Realized profit", netText(sale.Received-sale.Spent)))
		}
		return append(out, hint("Finish this project before working on another copy."))
	}
	sync := func(p *project.Purchase) {
		next, e := vm.sessions.store.SyncInvestment(s.ID, s.Revision, p)
		if e != nil {
			vm.desk.projects.loaded = false
			vm.desk.problem = e.Error()
			vm.redraw()
			return
		}
		vm.desk.projects.library = next
		v.linking = false
		v.linkKey = ""
		vm.desk.problem = ""
		vm.redraw()
	}
	if x := h.Investment; x != nil {
		total, known := x.Cost()
		label := "Purchase + crafts"
		if !known {
			label = "Known costs only"
		}
		rows := []formRow{heading("Linked inventory · " + h.Name), fact(label, sessionAmount(total))}
		if !x.Matches(s) || h.Key() != project.WorkKey(s.League, s.Current) {
			return append(rows, warning("Inventory is behind the confirmed project."), buttons(button("Sync confirmed steps", func() { sync(nil) })))
		}
		if !known {
			rows = append(rows, hint("Profit needs a purchase amount and a price for every confirmed step."))
		}
		if h.Listing != nil {
			rows = append(rows, fact("Current asking price", sessionAmount(h.Listing.Latest())), hint(h.ListingAdvice(time.Now())))
		}
		return append(rows, buttons(button("Value, list or sell", func() {
			fresh := vm.checkedHolding()
			if fresh.Key() == h.Key() {
				vm.openInventory(fresh)
			} else {
				vm.openInventory(h)
			}
		})))
	}
	if !v.linking {
		return []formRow{buttons(button("Link purchase and track profit", func() { v.linking = true; v.purchase = ""; v.linkKey = ""; v.strategy = ""; vm.redraw() }))}
	}
	rows := []formRow{heading("Which item did you start with?"), hint("Choose the exact purchase. Confirmed steps update its rolls and total cost. Changing the item closes its old local listing and clears its quote.")}
	for _, held := range lib.Owned {
		if !held.MatchesBase(s) {
			continue
		}
		price := "Unknown cost"
		if held.PaidKnown {
			price = sessionAmount(held.Paid)
		}
		rows = append(rows, buttons(formButton{held.Name + " · " + price, func() { v.linkKey = held.Key(); vm.redraw() }, v.linkKey == held.Key()}))
		if held.Key() == v.linkKey {
			for _, m := range held.Item.Mods {
				rows = append(rows, hint(m.Text))
			}
		}
	}
	rows = append(rows, buttons(formButton{"New purchase", func() { v.linkKey = ""; vm.redraw() }, v.linkKey == ""}))
	if v.linkKey == "" {
		rows = append(rows, field("Base price in divine", &v.purchase, "0 if free · blank if unknown"))
	}
	rows = append(rows, field("Strategy", &v.strategy, "Defaults to first confirmed action"), buttons(button("Cancel", func() { v.linking = false; vm.redraw() }), button("Confirm link", func() {
		p := &project.Purchase{Key: v.linkKey, Strategy: v.strategy, LibraryRevision: lib.Revision}
		if p.Key == "" && v.purchase != "" {
			n, e := readAmount(v.purchase)
			if e != nil {
				vm.desk.problem = e.Error()
				vm.redraw()
				return
			}
			p.Paid, p.Known = n, true
		}
		sync(p)
	})))
	return rows
}

func (vm *viewModel) correctMissingCost(s project.CraftSession) []formRow {
	i := slices.IndexFunc(s.History, func(e project.Entry) bool { return !e.Known })
	if i < 0 {
		return nil
	}
	v := &vm.desk.bench
	return []formRow{heading("Missing cost · " + s.History[i].Action), field("Actual spending in divine", &v.missing, "0 if free"), buttons(button("Confirm cost for step "+count(i+1), func() {
		n, err := readAmount(v.missing)
		if err != nil {
			vm.desk.problem = err.Error()
			vm.redraw()
			return
		}
		next := s
		next.History = slices.Clone(s.History)
		next.History[i].Known = true
		next.History[i].Cost = n
		next.Next, next.NextCost, next.NextKnown, next.Recipe = "", 0, false, nil
		if vm.storeSession(next) {
			v.missing = ""
			vm.desk.problem = ""
			vm.syncProjectCost()
			vm.solve()
		}
	}))}
}
func (vm *viewModel) syncProjectCost() {
	d := &vm.sessions
	if d.current == nil || vm.desk.noHistory {
		return
	}
	if _, e := d.store.SyncInvestment(d.current.ID, d.current.Revision, nil); e != nil {
		d.problem = "Step saved. Inventory needs review. " + e.Error()
		vm.desk.problem = d.problem
	}
	vm.desk.projects.loaded = false
	for other := range vm.links {
		if other != vm && !other.desk.inventory.editing {
			other.desk.projects.loaded = false
		}
	}
}
