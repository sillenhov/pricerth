package ui

import (
	"cmp"
	"fmt"
	"pricerth/internal/project"
	"slices"
	"strings"
	"time"
)

func (f flip) strategy() string {
	action := f.first
	if action == "" {
		action = f.action
	}
	k, _, _ := strings.Cut(action, "\n")
	return strings.TrimSpace(k)
}
func (f flip) capital() float64 { return f.item.cost + f.cost }
func (f flip) yield() float64 {
	if f.capital() <= 0 {
		return 0
	}
	return f.margin / f.capital()
}
func (f flip) downside() float64 { return max(0, 1-f.recovered) }
func (s *flipScan) rank(order string, stats map[string]project.Performance) []flip {
	compare := func(a, b flip) int {
		var d int
		x, y := stats[a.strategy()], stats[b.strategy()]
		switch order {
		case "Profit / div":
			d = cmp.Compare(b.yield(), a.yield())
		case "Lower risk":
			d = cmp.Compare(a.downside(), b.downside())
		case "48 h sales":
			d = cmp.Compare(y.Speed(), x.Speed())
		case "Less tied up":
			d = cmp.Compare(x.Committed, y.Committed)
		case "My sales":
			d = cmp.Compare((y.Proceeds(b.value)-b.capital())/b.capital(), (x.Proceeds(a.value)-a.capital())/a.capital())
		}
		if d != 0 {
			return d
		}
		return cmp.Compare(b.margin, a.margin)
	}
	list := slices.Clone(s.picks)
	if len(s.alternatives) > 0 {
		list = nil
		for _, xs := range s.alternatives {
			if len(xs) > 0 {
				list = append(list, slices.MinFunc(xs, compare))
			}
		}
	}
	slices.SortStableFunc(list, compare)
	return list
}
func (vm *viewModel) profitRanks(s *flipScan) ([]formRow, []flip, map[string]project.Performance) {
	var history map[string]project.Performance
	rows := []formRow{heading("Rank the best route for each base")}
	if !vm.desk.noHistory && vm.sessions.store.Dir != "" {
		if e := vm.loadLibrary(); e != nil {
			rows = append(rows, warning(e.Error()))
		} else {
			history = vm.desk.projects.library.Performance(vm.leagueName(), time.Now())
		}
	}
	d := &vm.desk.deals
	options := []string{"Margin", "Profit / div", "Lower risk"}
	if len(history) > 0 {
		options = append(options, "48 h sales", "My sales", "Less tied up")
	}
	order := d.profitOrder
	if !slices.Contains(options, order) {
		order = "Margin"
	}
	for g := range slices.Chunk(options, 3) {
		var bs []formButton
		for _, label := range g {
			bs = append(bs, formButton{label, func() { d.profitOrder = label; vm.redraw() }, order == label})
		}
		rows = append(rows, buttons(bs...))
	}
	if len(history) > 0 {
		rows = append(rows, hint("My sales discounts asking values using your median sale / first ask with 5+ equipment sales in 90 days. Other strategies use market values. Speed needs 5 observations. Tied-up cost includes unlisted projects."))
	}
	return rows, s.rank(order, history), history
}
func (vm *viewModel) profitDetails(f flip, v project.Performance) []formRow {
	rows := []formRow{fact("Estimated profit per divine", fmt.Sprintf("%+.3g div", f.yield())), fact("Rolls below cost or unpriced", targetOdds(f.downside()))}
	if v.Strategy != "" {
		rows = append(rows, hint("Your strategy · "+f.strategy()), fact("Known cost still held", sessionAmount(v.Committed)))
		rows = append(rows, hint(fmt.Sprintf("%d held · %d listed", v.Acquired, v.Listed)))
		if speed := v.Speed(); speed >= 0 {
			rows = append(rows, fact(fmt.Sprintf("Sold in 48 h · %d observed", v.Observed), targetOdds(speed)))
		}
		if v.Sold > 0 {
			rows = append(rows, fact("Median time to sale", fmt.Sprintf("%.1f h", v.MedianHours)))
		}
		if v.Sales >= 5 {
			adjusted := v.Proceeds(f.value) - f.capital()
			rows = append(rows, fact(fmt.Sprintf("Margin at your sale rate · %d sales", v.Sales), netText(adjusted)))
			if adjusted <= 0 {
				rows = append(rows, warning("Skip at this price. Your past discounts would erase the estimated profit."))
			}
		} else {
			rows = append(rows, hint("Using market values. Too few sales for a personal estimate."))
		}
	}
	return rows
}
func (vm *viewModel) personalDecision(f flip, sell float64) []formRow {
	if vm.desk.noHistory || vm.sessions.store.Dir == "" || vm.loadLibrary() != nil {
		return nil
	}
	l := vm.desk.projects.library
	v := l.Performance(vm.leagueName(), time.Now())[f.strategy()]
	var rows []formRow
	if s := vm.sessions.current; s != nil {
		h, _ := l.Linked(s.ID)
		if h.Investment != nil && h.PaidKnown && h.Investment.Matches(*s) {
			rows = append(rows, fact("Net at current sale value", netText(sell-h.Paid)))
		}
	}
	if v.Strategy == "" {
		return rows
	}
	rows = append(rows, heading("Your record · "+f.strategy()), fact("Known cost still held", sessionAmount(v.Committed)))
	net := v.Proceeds(f.value) - f.cost - sell
	if v.Sales >= 5 {
		rows = append(rows, fact("Extra after past discounts", netText(net)))
	}
	switch {
	case v.Sales >= 5 && net <= 0:
		rows = append(rows, warning("Sell as-is under your past discounts. Another craft would reduce the estimated return."))
	case v.WithCost >= 5 && v.Net < 0:
		rows = append(rows, warning("Pause and review. This strategy has lost currency across your recorded sales."))
	case v.Speed() >= 0 && v.Speed() < .5 && v.Open > 0:
		rows = append(rows, warning("Consider selling as-is if you need currency soon. Fewer than half sold within 48 hours and you still have open listings."))
	case v.Sales >= 5 && net > 0:
		rows = append(rows, hint("Continuing still has a positive estimated margin after your past discounts. Check that you can absorb a miss."))
	}
	return rows
}
func (vm *viewModel) openPurchase(f flip) {
	h := holdingFor(vm.leagueName(), f.item.item)
	h.PaidKnown = true
	h.Paid = f.item.cost
	vm.openInventory(h)
	v := &vm.desk.inventory
	if v.selected != "" {
		vm.desk.problem = "This exact roll is already held. Review the existing record."
		vm.redraw()
		return
	}
	v.stock.Strategy = f.strategy()
	vm.redraw()
}
