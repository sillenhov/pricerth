package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"pricerth/config"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

type inventoryView struct {
	expandedSale                                                                    int
	listings, logEdit                                                               bool
	ask, strategy, age                                                              string
	chart                                                                           chartView
	clearLeague                                                                     string
	open, confirm, selling, editing                                                 bool
	league, filter, query, selected, name, qty, unit, cost, sold, received, message string
	stock                                                                           project.Holding
	limit                                                                           int
}

func (vm *viewModel) openInventory(h project.Holding) {
	vm.desk.projects.loaded = false
	v := &vm.desk.inventory
	*v = inventoryView{open: v.open, league: vm.leagueName(), limit: 24}
	if h.League != "" {
		v.league = h.League
	}
	if err := vm.loadLibrary(); err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	lib := vm.desk.projects.library
	if v.league == "" {
		if len(lib.Owned) > 0 {
			v.league = lib.Owned[len(lib.Owned)-1].League
		} else if cfg, e := config.Load(); e == nil {
			v.league = cfg.League
		}
	}
	if h.Name != "" {
		v.edit(lib, h)
	}
	vm.changePage("Inventory")
}

func (v *inventoryView) edit(lib project.Library, h project.Holding) {
	v.selected, v.message = "", ""
	v.selling, v.confirm, v.editing = false, false, true
	for _, old := range lib.Owned {
		if old.League == h.League && old.Key() == h.Key() {
			v.selected = old.Key()
			if h.Unit > 0 && h.Quoted.After(old.Quoted) {
				old.Unit, old.Quoted, old.Check = h.Unit, h.Quoted, h.Check
			}
			h = old
			break
		}
	}
	v.stock = h
	v.logEdit = false
	v.age, v.ask, v.strategy = "", "", h.Strategy
	if h.Investment != nil {
		v.strategy = h.Investment.Strategy
	}
	if a := h.Listing; a != nil {
		v.ask = decimal(a.Latest())
		v.strategy = a.Strategy
	}
	v.name, v.qty, v.unit, v.cost, v.sold, v.received = h.Name, strconv.Itoa(max(1, h.Quantity)), "", "", "1", ""
	if h.Unit > 0 {
		v.unit = decimal(h.Unit)
	}
	if x := h.Investment; x != nil {
		if x.Known {
			v.cost = decimal(x.Price)
		}
	} else if h.PaidKnown {
		v.cost = decimal(h.Paid)
	}
}

func holdingFor(league string, it *parser.Item) project.Holding {
	h := project.Holding{Name: it.DisplayName(), League: league, Quantity: 1}
	if it.IsCurrency() {
		h.Quantity = max(1, it.StackSize)
	} else {
		h.Item = it
	}
	return h
}

func (vm *viewModel) checkedHolding() project.Holding {
	h := holdingFor(vm.leagueName(), vm.item)
	r := vm.res
	if r != nil && !vm.desk.items.preview && r.BoundKind == price.BoundNone && (r.Confidence == price.ConfidenceHigh || r.Confidence == price.ConfidenceMedium) && len(r.Cautions) == 0 && r.FilterError == "" {
		if n, ok := r.Rates.ToDivine(r.Headline); ok && n > 0 {
			h.Unit, h.Quoted = n, r.EstimatedAt
			if h.Item != nil && r.Basis == price.BasisSimilar && !vm.filters.active() && !r.EstimatedAt.IsZero() {
				var sample project.Sale
				sample.CaptureEstimate(r)
				h.Check = &project.CheckedValue{Fair: n, Features: sample.Features}
				if p := r.Suggestions; p != nil && p.Fair > 0 {
					h.Check.Fair, h.Check.Quick, h.Check.Patient = p.Fair, p.Quick, p.Patient
				}
			}
			if h.Quoted.IsZero() {
				h.Quoted = time.Now().UTC()
			}
		}
	}
	return h
}

func (vm *viewModel) inventoryCommit(lib project.Library, err error, note string) {
	if err == nil {
		err = vm.sessions.store.SaveLibrary(&lib)
	}
	vm.inventoryUpdated(lib, err, note)
}
func (vm *viewModel) inventoryUpdated(lib project.Library, err error, note string) {
	v := &vm.desk.inventory
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	vm.desk.problem = ""
	vm.desk.projects.library = lib
	vm.desk.trend.loaded = false
	v.editing, v.confirm, v.selling, v.message = false, false, false, note
	v.clearLeague = ""
	for other := range vm.links {
		if other != vm {
			other.desk.trend.loaded = false
			if !other.desk.inventory.editing {
				other.desk.projects.loaded = false
			}
		}
	}
	vm.redraw()
}

func (vm *viewModel) saveHolding() {
	v, lib := &vm.desk.inventory, vm.desk.projects.library
	h := v.stock
	h.League = strings.TrimSpace(v.league)
	h.Name = strings.TrimSpace(v.name)
	var err error
	if h.Quantity, err = strconv.Atoi(strings.TrimSpace(v.qty)); err != nil || h.Quantity < 1 || h.Quantity > 1000000 {
		vm.desk.problem = "Enter 1 to 1,000,000 whole units."
		vm.redraw()
		return
	}
	if h.League == "" || h.Name == "" {
		vm.desk.problem = "Enter a league and material name."
		vm.redraw()
		return
	}
	if v.selected == "" && h.Item == nil && lib.Stock(h.League, h.Name) > 0 {
		vm.desk.problem = "Already owned. Select the existing row to update its total."
		vm.redraw()
		return
	}
	if v.selected != "" && (v.selected != h.Key() || v.stock.League != h.League) {
		vm.desk.problem = "Use a new entry for another league or material."
		vm.redraw()
		return
	}
	h.Unit, h.Paid = 0, 0
	if v.unit != "" {
		h.Unit, err = readAmount(v.unit)
	}
	if h.Unit != v.stock.Unit {
		h.Quoted = time.Time{}
		h.Check = nil
	}
	h.PaidKnown = v.cost != ""
	if err == nil && h.PaidKnown {
		h.Paid, err = readAmount(v.cost)
	}
	if err != nil {
		vm.desk.problem = err.Error()
		vm.redraw()
		return
	}
	if h.Investment != nil {
		h = h.Purchase(h.Paid, h.PaidKnown)
	}
	next, err := lib.SetHolding(h)
	v.league = h.League
	vm.inventoryCommit(next, err, "Saved "+h.Name+".")
}

func (vm *viewModel) inventoryEditor(lib project.Library) []formRow {
	v := &vm.desk.inventory
	cancel := button("Cancel", func() { v.editing = false; vm.desk.problem = ""; vm.redraw() })
	if v.logEdit {
		return vm.askEditor(lib)
	}
	if v.selling {
		return []formRow{heading("Confirm sale · " + v.name), hint("Reduces stock and records one sale in Projects. Enter the full amount received for this quantity."), field("Quantity sold · own "+count(v.stock.Quantity), &v.sold, "1"), field("Total received in divine", &v.received, "Required"), buttons(cancel, button("Confirm sale", func() {
			n, _ := strconv.Atoi(strings.TrimSpace(v.sold))
			amount, _ := readAmount(v.received)
			if v.stock.Investment != nil {
				if n != 1 {
					vm.desk.problem = "A linked project represents one item."
					vm.redraw()
					return
				}
				next, err := vm.sessions.store.SellLinked(lib, v.stock, amount)
				if _, sale := next.Linked(v.stock.Investment.Session); sale != nil {
					vm.readSessions()
					if s := vm.sessions.current; s != nil && s.ID == v.stock.Investment.Session {
						vm.sessions.stale = true
					}
					if err != nil {
						vm.desk.projects.loaded = false
					}
				}
				vm.inventoryUpdated(next, err, "Sale recorded with purchase and confirmed expenses.")
				return
			}
			next, err := lib.SellHolding(v.league, v.selected, n, amount)
			vm.inventoryCommit(next, err, "Sale recorded and stock updated.")
		}))}
	}
	if v.confirm {
		return []formRow{warning("Remove " + v.name + " from inventory without recording a sale?"), buttons(cancel, button("Remove holding", func() {
			next, e := lib.RemoveHolding(v.league, v.selected)
			vm.inventoryCommit(next, e, "Holding removed.")
		}))}
	}
	var rows []formRow
	if v.stock.Item == nil && v.selected == "" {
		rows = append(rows, field("League", &v.league, "League name"), field("Currency or crafting material", &v.name, "Exact name, e.g. Exalted Orb"))
	} else {
		rows = append(rows, heading(v.name), hint(v.league+" · set total quantity owned"))
	}
	if v.stock.Item != nil && v.selected == "" && v.stock.Strategy != "" {
		rows = append(rows, warning("Only save after buying the item. Confirm the price paid. This records a local purchase."), hint("Strategy · "+v.stock.Strategy))
	}
	if x := v.stock.Investment; x != nil {
		rows = append(rows, investmentRows(x)...)
		rows = append(rows, field("Value in divine", &v.unit, "Blank for unpriced"), field("Base purchase price", &v.cost, "Exclude craft costs · 0 if free"))
	} else {
		rows = append(rows, field("Quantity owned", &v.qty, "1"), field("Value per unit in divine", &v.unit, "Blank for unpriced"), field("Cost per unit in divine", &v.cost, "Blank for unknown, 0 if free"))
	}
	if !v.stock.Quoted.IsZero() {
		rows = append(rows, hint("Last valued "+v.stock.Quoted.Local().Format("2 Jan 2006 · 15:04")+". Review before saving."))
	}
	rows = append(rows, buttons(cancel, button("Save holding", vm.saveHolding)))
	if v.selected != "" {
		rows = append(rows, buttons(button("Manage listing", func() { v.logEdit = true; vm.redraw() })))
		rows = append(rows, buttons(button("Record sale…", func() { v.selling = true; vm.redraw() }), button("Remove…", func() { v.confirm = true; vm.redraw() })))
		if it := v.stock.Item; it != nil && vm.desk.items.open != nil {
			rows = append(rows, buttons(vm.openItemButton(project.WorkItem{ID: v.selected, League: v.league, Item: it, Page: "Items"})))
		}
	}
	return rows
}

func (vm *viewModel) inventoryRows() ([]formRow, []formRow) {
	v := &vm.desk.inventory
	back := button("Saved items", func() { v.open = false; vm.desk.problem = ""; vm.redraw() })
	reload := button("Reload stock", func() { vm.openInventory(project.Holding{League: v.league}) })
	left := []formRow{buttons(back, reload)}
	if err := vm.loadLibrary(); err != nil {
		return left, []formRow{warning(err.Error())}
	}
	lib := vm.desk.projects.library
	if v.message != "" {
		left = append(left, callout(v.message))
	}
	if v.listings && !v.editing {
		return vm.listingRows(lib)
	}
	if v.editing {
		left = append(left, vm.inventoryEditor(lib)...)
	} else {
		left = append(left, buttons(button("Listings and sales", func() { v.listings = true; vm.redraw() })))
		left = append(left, heading("Owned items & currency"), hint("Only items you add count. Values are per unit in divine. Update quantities after spending."))
		var leagues []string
		add := func(s string) {
			if s != "" && !slices.Contains(leagues, s) {
				leagues = append(leagues, s)
			}
		}
		add(v.league)
		add(vm.leagueName())
		for _, h := range lib.Owned {
			add(h.League)
		}
		for _, s := range lib.Sales {
			add(s.League)
		}
		for _, s := range lib.Wealth {
			add(s.League)
		}
		if v.league == "" && len(leagues) > 0 {
			v.league = leagues[0]
		}
		for group := range slices.Chunk(leagues, 2) {
			var bs []formButton
			for _, league := range group {
				bs = append(bs, formButton{league, func() {
					v.league = league
					v.chart = chartView{}
					v.clearLeague = ""
					v.message = ""
					v.limit = 24
					vm.redraw()
				}, v.league == league})
			}
			left = append(left, buttons(bs...))
		}
		if !vm.home && vm.item != nil && vm.leagueName() != "" {
			left = append(left, primary("Add or update checked item", func() { vm.openInventory(vm.checkedHolding()) }))
		}
		left = append(left, buttons(button("Add currency or material", func() { v.edit(lib, project.Holding{League: v.league}); vm.redraw() })), field("Find holdings", &v.filter, "Item or material name"), buttons(button("Search", func() { v.query = strings.ToLower(strings.TrimSpace(v.filter)); v.limit = 24; vm.redraw() }), button("Show all", func() { v.filter, v.query = "", ""; v.limit = 24; vm.redraw() })))
		found := 0
		for _, h := range lib.Owned {
			if h.League != v.league || !strings.Contains(strings.ToLower(h.Name), v.query) {
				continue
			}
			found++
			if found > v.limit {
				left = append(left, buttons(button("More holdings", func() { v.limit += 24; vm.redraw() })))
				break
			}
			label := fmt.Sprintf("%d × %s", h.Quantity, h.Name)
			if h.Unit > 0 {
				label += " · " + sessionAmount(float64(h.Quantity)*h.Unit)
			} else {
				label += " · Unpriced"
			}
			left = append(left, buttons(button(label, func() { v.edit(lib, h); vm.redraw() })))
		}
	}
	if v.league == "" {
		return left, []formRow{hint("Choose a league or add your first holding.")}
	}
	if v.editing && v.logEdit {
		return left, vm.holdingTimeline(v.stock, time.Now())
	}
	right := vm.wealthRows(lib, v.league)
	if !v.editing {
		right = append(right, hint("Local prices use newer supported checks from the last day and watched materials from the last hour. No new searches."))
		right = append(right, buttons(button("Use local prices", vm.revalueInventory), button("Save value snapshot", func() {
			next, err := lib.SnapshotWealth(v.league, time.Now())
			vm.inventoryCommit(next, err, "Snapshot saved.")
		})))
	}
	if !v.editing && slices.ContainsFunc(lib.Wealth, func(w project.WealthPoint) bool { return w.League == v.league }) {
		if v.clearLeague == v.league {
			right = append(right, warning("Remove value snapshots for "+v.league+"? Holdings and sales will stay."), buttons(button("Cancel", func() { v.clearLeague = ""; vm.redraw() }), button("Confirm removal", func() {
				next := lib
				next.Wealth = slices.DeleteFunc(slices.Clone(lib.Wealth), func(w project.WealthPoint) bool { return w.League == v.clearLeague })
				vm.inventoryCommit(next, nil, "Value snapshots removed.")
			})))
		} else {
			right = append(right, buttons(button("Clear value snapshots…", func() { v.clearLeague = v.league; vm.redraw() })))
		}
	}
	return left, right
}

func (vm *viewModel) wealthRows(lib project.Library, league string) []formRow {
	b := lib.Balance(league, time.Now())
	rows := []formRow{heading("Portfolio · " + league), fact("Estimated value", sessionAmount(b.Value)), fact("Unpriced holdings", count(b.Unpriced))}
	if b.Old > 0 {
		rows = append(rows, warning(plural(b.Old, "value is", "values are")+" over a day old."))
	}
	if b.Entries > b.Unpriced+b.UnknownCost {
		rows = append(rows, fact("Unrealized gain · known costs", fmt.Sprintf("%+.5g div", b.KnownValue-b.Cost)))
	}
	rows = append(rows, fact("Sales received", sessionAmount(b.Proceeds)), fact("Realized profit · known costs", fmt.Sprintf("%+.5g div", b.Profit)))
	if b.UnknownCost+b.UnknownSales > 0 {
		rows = append(rows, hint("Unknown costs excluded from gains · "+plural(b.UnknownCost, "holding", "holdings")+" and "+plural(b.UnknownSales, "sale", "sales")))
	}
	rows = append(rows, heading("Value snapshots"), hint("Includes changes in stock. A change in value alone is not profit."))
	var samples []chartPoint
	for i := len(lib.Wealth) - 1; i >= 0; i-- {
		p := lib.Wealth[i]
		if p.League != league {
			continue
		}
		samples = append(samples, chartPoint{p.At, p.Value, count(p.Missing) + " unpriced"})
	}
	rows = append(rows, vm.chartRows(&vm.desk.inventory.chart, samples)...)
	var recent []project.Sale
	for _, s := range lib.Sales {
		if s.League == league && s.SpentKnown {
			recent = append(recent, s)
		}
	}
	slices.SortStableFunc(recent, func(a, b project.Sale) int { return b.At.Compare(a.At) })
	if len(recent) > 0 {
		rows = append(rows, heading("Latest realized profits"))
	}
	for _, s := range recent[:min(8, len(recent))] {
		rows = append(rows, fact(s.At.Local().Format("2 Jan")+" · "+s.Name, fmt.Sprintf("%+.5g div", s.Received-s.Spent)))
	}
	return rows
}
