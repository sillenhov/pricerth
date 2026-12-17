package ui

import (
	"cmp"
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"slices"
	"strings"
	"time"
)

func netText(x float64) string { return fmt.Sprintf("%+.3g div", x) }
func askHistory(h project.Holding, now time.Time) []formRow {
	a := h.Listing
	if a == nil {
		return []formRow{hint("List the item in game, then record the asking price here.")}
	}
	first := a.Changes[0]
	rows := []formRow{heading("Listed · " + h.Name), fact("Time unsold", fmt.Sprintf("%.1f days", max(0, now.Sub(first.At).Hours()/24))), fact("Original per unit", sessionAmount(first.Unit)), fact("Current per unit", sessionAmount(a.Latest())), fact("Change", fmt.Sprintf("%+.1f%%", 100*(a.Latest()/first.Unit-1))), hint(h.ListingAdvice(now))}
	if h.PaidKnown {
		rows = append(rows, fact("Estimated net at ask per unit", netText(a.Latest()-h.Paid)))
	}
	for i := len(a.Changes) - 1; i >= 0; i-- {
		x := a.Changes[i]
		rows = append(rows, fact(x.At.Local().Format("2 Jan 2006 · 15:04"), sessionAmount(x.Unit)))
	}
	return rows
}
func (vm *viewModel) askEditor(lib project.Library) []formRow {
	v := &vm.desk.inventory
	h := v.stock
	rows := []formRow{buttons(button("Back to holding", func() { v.logEdit = false; vm.redraw() })), heading("Track a listing"), hint("Local notes only. Record each price after you change it in game."), field("Ask per unit · div", &v.ask, "Required"), field("Strategy", &v.strategy, "First craft step or custom label")}
	if h.Listing == nil {
		rows = append(rows, field("Already listed · hours", &v.age, "0 for a new listing"))
	}
	if r := vm.desk.tree.route; r != nil && r.Strategy() != "" {
		rows = append(rows, buttons(button("Use simulated strategy", func() { v.strategy = r.Strategy(); vm.redraw() })))
	}
	rows = append(rows, buttons(button("Record asking price", func() {
		price, e := readAmount(v.ask)
		age := 0.
		if h.Listing == nil && v.age != "" && e == nil {
			age, e = readAmount(v.age)
		}
		if e != nil || age < 0 || age > 8760 || price <= 0 {
			vm.desk.problem = "Enter a positive price and at most one year of elapsed hours."
			vm.redraw()
			return
		}
		next, err := lib.ListAt(h.League, h.Key(), v.strategy, price, time.Now().Add(-time.Duration(age*float64(time.Hour))))
		v.listings = true
		vm.inventoryCommit(next, err, "Saved asking price.")
	})))
	if h.Listing != nil {
		rows = append(rows, buttons(button("Record sale…", func() { v.logEdit = false; v.selling = true; vm.redraw() }), button("Mark withdrawn", func() {
			next, err := lib.Withdraw(h.League, h.Key(), time.Now())
			v.listings = true
			vm.inventoryCommit(next, err, "Closed without recording a sale.")
		})))
	}
	return rows
}
func (vm *viewModel) listingRows(lib project.Library) ([]formRow, []formRow) {
	v := &vm.desk.inventory
	now := time.Now()
	l := []formRow{buttons(button("Back to inventory", func() { v.listings = false; vm.redraw() })), heading("Open listings · " + v.league), hint("Choose a holding in Inventory and use Manage listing to start tracking.")}
	if v.message != "" {
		l = append(l, callout(v.message))
	}
	for _, h := range lib.Owned {
		if h.League != v.league || h.Listing == nil {
			continue
		}
		a := h.Listing
		l = append(l, heading(h.Name), fact(fmt.Sprintf("%.1f days unsold", max(0, now.Sub(a.Changes[0].At).Hours()/24)), sessionAmount(a.Latest())+" each"), hint(h.ListingAdvice(now)), buttons(button("Price history and sale", func() { v.edit(lib, h); v.logEdit = true; vm.redraw() })))
	}
	r := []formRow{heading("Sales by strategy"), hint("48-hour rate counts confirmed sales and unsold lots observed for at least 48 hours. Partial sales count separately. Profit uses known costs only.")}
	for _, x := range lib.Liquidity(v.league, now) {
		name := x.Strategy
		if name == "" {
			name = "Unlabelled"
		}
		r = append(r, heading(name), hint(fmt.Sprintf("%d sold · %d open · %d withdrawn", x.Sold, x.Open, x.Withdrawn)), fact("Known cost still listed", sessionAmount(x.UnsoldCost)))
		if x.WithCost > 0 {
			r = append(r, fact("Realized profit · "+count(x.WithCost)+" sales", netText(x.Net)))
		}
		if x.Sold > 0 {
			r = append(r, fact("Median time to sell", fmt.Sprintf("%.1f h", x.MedianHours)))
		}
		if x.Observed > 0 {
			r = append(r, fact("Sold within 48 hours", fmt.Sprintf("%d / %d · %.0f%%", x.Within48, x.Observed, 100*float64(x.Within48)/float64(x.Observed))))
		}
	}
	r = append(r, heading("Recent sales"))
	shown := 0
	for i := len(lib.Sales) - 1; i >= 0 && shown < 30; i-- {
		s := lib.Sales[i]
		if s.League != v.league {
			continue
		}
		shown++
		r = append(r, fact(s.Name, sessionAmount(s.Received)))
		if s.SpentKnown {
			r = append(r, fact("Realized net", netText(s.Received-s.Spent)))
		} else {
			r = append(r, hint("Realized net unknown · missing cost"))
		}
		id := i + 1
		if v.expandedSale == id {
			r = append(r, buttons(button("Hide history", func() { v.expandedSale = 0; vm.redraw() })))
			r = append(r, saleTimeline(s)...)
		} else {
			r = append(r, buttons(button("Sale history · "+s.At.Local().Format("2 Jan 2006"), func() { v.expandedSale = id; vm.redraw() })))
		}
	}
	return l, r
}
func (vm *viewModel) businessRows(v *trialView, s craft.TrialResult) []formRow {
	b := s.Business
	rows := []formRow{heading("Profit after failures"), fact("Mean net per run", netText(b.Mean)), fact("Median net", netText(b.Median)), fact("10th percentile", netText(b.P10)), fact("Chance of a loss", targetChance(float64(b.Losses)/craft.TrialCount)), fact("Capital to reserve", vm.reserveCost(b.Capital))}
	if s.Successes > 0 {
		rows = append(rows, fact("Break-even resale", vm.targetCost(b.BreakEven)))
	} else {
		rows = append(rows, warning("No successes sampled. Break-even is unknown."))
	}
	rows = append(rows, hint("Assumes successful items sell at your price and ordinary misses sell for the entered recovery. A lost tier has zero recovery. Proceeds never fund another attempt."))
	if len(v.investment) == 0 {
		return append(rows, hint("No protected route to rank with these costs."))
	}
	rows = append(rows, heading("Compare protected routes"))
	var sorters []formButton
	for _, order := range []string{"Profit", "Risk", "Capital", "Sales speed"} {
		sorters = append(sorters, formButton{order, func() { v.order = order; vm.redraw() }, v.order == order || v.order == "" && order == "Profit"})
	}
	rows = append(rows, buttons(sorters...), hint("Up to 12 routes. Sales speed uses the 48-hour rate for the same strategy label with at least three observations."))
	history := map[string]project.Liquidity{}
	if lib, e := vm.sessions.store.LoadLibrary(); e == nil {
		for _, l := range lib.Liquidity(vm.leagueName(), time.Now()) {
			history[l.Strategy] = l
		}
	} else {
		rows = append(rows, warning(e.Error()))
	}
	speed := func(k string) float64 {
		x := history[k]
		if x.Observed < 3 {
			return -1
		}
		return float64(x.Within48) / float64(x.Observed)
	}
	models := slices.Clone(v.investment)
	slices.SortStableFunc(models, func(x, y craft.Investment) int {
		a, b := x.Trial.Business, y.Trial.Business
		d := 0
		switch v.order {
		case "Risk":
			d = cmp.Compare(a.Losses, b.Losses)
		case "Capital":
			d = cmp.Compare(a.Capital, b.Capital)
		case "Sales speed":
			d = cmp.Compare(speed(y.Strategy), speed(x.Strategy))
		}
		if d != 0 {
			return d
		}
		return cmp.Compare(b.Mean, a.Mean)
	})
	for i, x := range models {
		a := x.Trial.Business
		rows = append(rows, heading(count(i+1)+" · "+x.Strategy), fact("Average profit", netText(a.Mean)), fact("Risk of loss", targetChance(float64(a.Losses)/craft.TrialCount)), fact("Capital", vm.reserveCost(a.Capital)))
		if a.Capital > 0 {
			rows = append(rows, fact("Return on reserved capital", fmt.Sprintf("%+.1f%%", 100*a.Return)))
		}
		if rate := speed(x.Strategy); rate >= 0 {
			rows = append(rows, fact("Sold in 48 hours", fmt.Sprintf("%.0f%% of %d", rate*100, history[x.Strategy].Observed)))
		} else {
			rows = append(rows, hint("Too few sales observations for this strategy."))
		}
		if len(x.Route.Steps) > 1 {
			next, _, _ := strings.Cut(x.Route.Steps[1], "\n")
			rows = append(rows, hint("Possible next step  "+next))
		}
		rows = append(rows, buttons(button("Inspect this route", func() { vm.desk.tree.route = &x.Route; vm.desk.tree.trials = nil; vm.redraw() })))
	}
	return rows
}
