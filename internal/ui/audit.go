package ui

import (
	"context"
	"fmt"
	"pricerth/internal/watch"
	"time"
)

type auditView struct {
	page, query     string
	options, basket []watch.Quote
}

func (vm *viewModel) openAudit(page string) {
	if vm.desk.market.res != vm.res {
		vm.evidenceRows()
	}
	vm.desk.market.audit.page = page
	vm.changePage("Evidence")
}

func (vm *viewModel) cohortRows() []formRow {
	r := vm.res
	c := vm.desk.market.cohort
	rows := []formRow{buttons(button("Pricing diagnostics", func() { vm.openAudit("Category") }))}
	if r.Item != nil && r.Mine != nil && !r.Item.IsGem() && r.Mine.Sockets > 0 {
		rows = append(rows, buttons(button("Rune replacement costs", func() { vm.openAudit("Sockets") })))
	}
	if len(c.Features) == 0 || len(r.Compared) == 0 {
		return rows
	}
	if rev := r.Revision; rev != nil {
		rows = append(rows, heading("Why the estimate changed"), fact("Original estimate", vm.targetCost(rev.Original)), fact("Revised from similar asks", vm.targetCost(rev.Low)), hint("At least five independent sellers agree more closely with one another than with the original estimate. Check these offers before listing."))
	}
	if len(c.Minimums) > 0 && (c.Warning != "" || c.Sellers < 5 || r.Revision != nil) && vm.reprice && vm.filters.original != nil && !vm.filters.pending {
		rows = append(rows, buttons(button("Review a stricter search", func() { vm.reviewRequirements(c.Minimums) })), hint("Locks the base and defining rolls. Review the minimums, then preview the search."))
	}
	rows = append(rows, heading("Defining stats · same base"))
	for _, f := range c.Features {
		rows = append(rows, hint(f))
	}
	rows = append(rows, fact("Close sellers with this combination", count(c.Sellers)), fact("Sellers meeting every value", count(c.AtLeast)))
	if c.Low > 0 {
		rows = append(rows, fact("Middle half of matching asks", vm.targetCost(c.Low)+" – "+vm.targetCost(c.High)), fact("Median ask", vm.targetCost(c.Median)))
	} else {
		rows = append(rows, hint("Fewer than three close sellers. No independent range."))
	}
	if c.Missing > 0 {
		rows = append(rows, warning(plural(c.Missing, "lower ask misses", "lower asks miss")+" a defining stat."))
	}
	if c.Unusual > 0 {
		rows = append(rows, warning("Isolated low ask excluded from this range · "+vm.targetCost(c.Cheapest)))
	}
	if xs := r.StatContrasts(); len(xs) > 0 {
		rows = append(rows, heading("Difference at each minimum"), hint("Median ask with this roll minus asks below it. Other defining minimums held. These differences can overlap."))
		for _, x := range xs {
			rows = append(rows, fact(x.Label, netText(x.Difference)), hint(fmt.Sprintf("%d sellers at or above · %d below", x.With, x.Without)))
		}
	}
	if c.UpgradeLow > 0 {
		rows = append(rows, heading("Stronger alternatives"), fact("Lower quartile · "+count(c.Upgrades)+" sellers", vm.targetCost(c.UpgradeLow)), hint("At least one defining stat is over 10% higher. This is a separate comparison."))
	}
	return rows
}

func (vm *viewModel) auditRows() ([]formRow, []formRow) {
	v := &vm.desk.market.audit
	left := []formRow{buttons(button("Back to evidence", func() { vm.cancelJob(); v.page = ""; vm.redraw() }))}
	if v.page == "Sockets" {
		m := vm.res.Mine
		left = append(left, heading("Socketed effects"))
		for _, mod := range m.Mods {
			if mod.Domain == "rune" {
				left = append(left, hint(mod.Text))
			}
		}
		left = append(left, hint("Choose the exact augments. Copied effects may match several runes. Search uses the enabled poe.ninja feed."), field("Name", &v.query, "Part of the item name"))
		var bs []formButton
		for _, kind := range []string{"Runes", "SoulCores", "Idols"} {
			bs = append(bs, button(kind, func() {
				q, league := v.query, vm.leagueName()
				v.options = nil
				vm.runJob("Fetching replacement prices…", func(ctx context.Context) (func(), error) {
					qs, err := watch.Find(ctx, league, kind, q)
					return func() { v.options = qs }, err
				})
			}))
		}
		left = append(left, buttons(bs...))
		for _, q := range v.options[:min(len(v.options), 25)] {
			left = append(left, buttons(button(q.Name+" · "+vm.targetCost(q.Unit), func() {
				if len(v.basket) < m.Sockets {
					v.basket = append(v.basket, q)
				}
				vm.redraw()
			})))
		}
		right := []formRow{heading("Replacement basket"), fact("Selected", fmt.Sprintf("%d of %d sockets", len(v.basket), m.Sockets))}
		total := 0.
		for _, q := range v.basket {
			right = append(right, fact(q.Name, vm.targetCost(q.Unit)))
			total += q.Unit
			if time.Since(q.At) > watch.Interval {
				right = append(right, warning("Quote over an hour old. Refresh before spending."))
			}
		}
		right = append(right, fact("Replacement cost", vm.targetCost(total)), hint("Effects can already contribute to displayed stats. Replacement cost stays separate from resale."), buttons(button("Clear basket", func() { v.basket = nil; vm.redraw() })))
		return left, right
	}
	left = append(left, heading("Pricing diagnostics · "+vm.leagueName()), hint("Confirmed sales with a recorded estimate. Error is measured against the amount received. Positive bias means the estimate was high."))
	var bs []formButton
	for _, s := range []string{"Category", "Price", "Rolls"} {
		bs = append(bs, formButton{s, func() { v.page = s; vm.redraw() }, s == v.page})
	}
	left = append(left, buttons(bs...), hint("Roll groups use defining stats recorded at the check. Small samples and completed sales alone can mislead."))
	lib, e := vm.sessions.store.LoadLibrary()
	if e != nil {
		return left, []formRow{warning(e.Error())}
	}
	if r := vm.res; r != nil && r.Item != nil && r.Suggestions != nil {
		g := r.Suggestions
		a := lib.MarketResponse(vm.leagueName(), r.Item.Class, g.Fair, time.Now())
		left = append(left, heading("Your market · "+r.Item.Class), hint("Same league, similar prices, last 60 days. Each prediction uses only earlier sales."), fact("Sales with estimates", count(a.Sold)), fact("Unsold after 48 hours", count(a.Open)), fact("Cuts over 10%", count(a.Reduced)))
		if a.Tested > 0 {
			left = append(left, fact("Historical error · market → adjusted", fmt.Sprintf("%.1f%% → %.1f%%", a.MarketError*100, a.AdjustedError*100)))
		}
		if a.Factor > 0 {
			left = append(left, fact("Category asking price", vm.targetCost(max(g.Quick, min(g.Patient, g.Fair*a.Factor)))), hint("Capped at 12% within the supported range. This suggestion leaves the market estimate intact."))
		} else {
			left = append(left, hint(a.Reason))
		}
	}
	var right []formRow
	for _, a := range lib.Accuracy(vm.leagueName(), v.page) {
		right = append(right, heading(a.Group+" · "+plural(a.Count, "sale", "sales")), fact("Median absolute error", fmt.Sprintf("%.1f%%", 100*a.Error)), fact("Median bias", fmt.Sprintf("%+.1f%%", 100*a.Bias)), fact("Within 25%", count(a.Within)), fact("Off by more than 2×", count(a.Misses)))
		if a.Count < 5 {
			right = append(right, hint("Small sample"))
		} else if a.Error > .25 {
			right = append(right, warning("Review these estimates before listing."))
		}
	}
	if len(right) == 0 {
		right = append(right, hint("Record a sale in Projects with an estimated price to start."))
	}
	return left, right
}
