package ui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func profitDiv(v float64) string  { return fmt.Sprintf("%.4g div", v) }
func profitGain(v float64) string { return fmt.Sprintf("%+.4g div", v) }
func profitROI(v float64) string  { return fmt.Sprintf("%+.1f%%", v*100) }

func (vm *viewModel) profitCards() []formRow {
	s := &vm.desk.finder
	r := s.report
	if r == nil {
		return nil
	}
	title := s.applied.Class
	if s.applied.Base != "" {
		title = s.applied.Base
	}
	out := []formRow{heading(fmt.Sprintf("%s · %d checked", title, r.Checked)), hint(fmt.Sprintf("%s · %s · %d asks · min %s and %.1f%%", r.League, r.At.Local().Format("15:04:05"), r.Offered, profitDiv(s.applied.MinProfit), s.applied.MinROI*100))}
	if r.Skipped > 0 || r.Stale > 0 {
		out = append(out, hint(fmt.Sprintf("%d stale offers excluded · %d beyond the cheapest 32. Narrow your filters.", r.Stale, r.Skipped)))
	}
	if time.Since(r.At) >= price.ResultTTL {
		out = append(out, warning("Snapshot expired. Refresh before relying on these prices."))
	}
	controls := []formButton{button("Trade site", vm.openProfitSearch), button("Refresh", func() { vm.scanProfit(true) }), button("Sort · "+s.order, func() { s.sort = !s.sort; vm.redraw() })}
	out = append(out, buttons(controls...))
	if s.sort {
		for _, names := range [][3]string{{"Profit", "ROI", "Capital"}, {"Expected", "Chance", "Downside"}} {
			var bs []formButton
			for _, order := range names {
				bs = append(bs, formButton{order, func() { s.order = order; s.sort = false; s.offset = 0; vm.redraw() }, s.order == order})
			}
			out = append(out, buttons(bs...))
		}
	}
	var groups []formButton
	var offers []profit.Choice
	for _, g := range []string{profit.Recommended, profit.Risk, profit.Missing} {
		n := 0
		for _, v := range r.Results {
			if v.Group == g {
				n++
				if s.group == g {
					offers = append(offers, v)
				}
			}
		}
		groups = append(groups, formButton{g + " " + count(n), func() { s.group = g; s.offset = 0; vm.redraw() }, s.group == g})
	}
	out = append(out, buttons(groups...))
	if len(offers) == 0 {
		return append(out, hint("No matches here. Check another item, broaden filters or import more comparable offers."))
	}
	profit.Sort(offers, s.order)
	if s.offset >= len(offers) {
		s.offset = 0
	}
	const per = 3
	if len(offers) > per {
		out = append(out, buttons(button("‹ Previous", func() { s.offset = max(0, s.offset-per); vm.redraw() }), button(fmt.Sprintf("%d–%d of %d   Next ›", s.offset+1, min(len(offers), s.offset+per), len(offers)), func() { s.offset += per; vm.redraw() })))
	}
	for _, c := range offers[s.offset:min(len(offers), s.offset+per)] {
		l, q := c.Offer.Listing, c.Quote
		inspect := func() { s.selected = &c; s.normalized = false; vm.redraw() }
		description := c.Action()
		if len(c.Steps) == 0 && !q.Complete {
			description = "Check eligibility"
		}
		gear := summaryTile(l.Item, description)
		gear.tiles[0].press = inspect
		out = append(out, gear)
		if q.Complete && q.Coverage > 0 {
			evidence := fmt.Sprintf("%d+ close sellers · resale depends on a buyer", q.Sellers)
			if len(c.Outcomes) > 1 {
				evidence = fmt.Sprintf("%d+ close sellers · %.1f%% of rolls cover costs at estimated asks", q.Sellers, 100*q.BreakEven)
			}
			out = append(out, fact("Buy · materials · average resale", profitDiv(l.Divine)+" · "+profitDiv(q.Cost)+" · "+profitDiv(q.Expected)), fact("Conservative profit · ROI", profitGain(q.Conservative)+" · "+profitROI(q.ROI)), hint(evidence))
		} else {
			out = append(out, fact("Asking price", profitDiv(l.Divine)))
		}
		if c.Group != profit.Recommended {
			out = append(out, warning(c.Reason))
		}
		bs := []formButton{button("Inspect", inspect)}
		if c.Offer.Item != nil {
			bs = append(bs, button("Simulate", func() { vm.transferOffer(c, "Sandbox") }))
		}
		bs = append(bs, button("Trade site", func() { vm.openOfferSearch(c, false) }))
		out = append(out, buttons(bs...))
	}
	return out
}

func (vm *viewModel) openOfferSearch(c profit.Choice, finished bool) {
	s := &vm.desk.finder
	if s.report == nil {
		return
	}
	it := c.Offer.Item
	if finished {
		it = c.Projected
	}
	f := s.applied
	if t := c.Offer.Listing.Item; t != nil {
		f.Base = t.BaseType
		f.Rarity = t.Rarity
	}
	vm.browseProfit(profit.TradeURL(s.report.League, f, it))
}

func (vm *viewModel) opportunityRows(c profit.Choice) ([]formRow, []formRow) {
	s := &vm.desk.finder
	check, q, l := s.report, c.Quote, c.Offer.Listing
	action := c.Action()
	if len(c.Steps) == 0 && !q.Complete {
		action = "Check eligibility"
	}
	left := []formRow{buttons(button("‹ Results", func() { s.selected = nil; vm.redraw() }), button("Refresh search", func() { vm.scanProfit(true) })), summaryTile(l.Item, "Listed for "+profitDiv(l.Divine)), heading(action)}
	if c.Group == profit.Recommended {
		left = append(left, callout(c.Reason))
	} else {
		left = append(left, warning(c.Reason))
	}
	if time.Since(check.At) >= price.ResultTTL {
		left = append(left, warning("Snapshot expired. Refresh the search before buying."))
	}
	if q.Complete && q.Coverage > 0 {
		left = append(left, fact("Conservative profit", profitGain(q.Conservative)+" · "+profitROI(q.ROI)), fact("Buy at most for both targets", profitDiv(q.MaxBuy)), fact("Total investment", profitDiv(q.Investment)))
		if c.Group != profit.Recommended {
			left = append(left, hint("The ceiling is theoretical. This route fails at least one check."))
		}
	}
	if len(c.Steps) > 0 {
		left = append(left, heading("Steps · material cost"))
		for i, step := range c.Steps {
			label := step.Material
			if step.Count > 1 {
				label = fmt.Sprintf("%d × %s", step.Count, label)
			}
			amt := "Unknown"
			if step.Known {
				amt = profitDiv(step.Cost)
			}
			if step.UpperBound {
				label = "Up to " + label
			}
			left = append(left, fact(fmt.Sprintf("%d. %s", i+1, label), amt))
		}
		if q.Known {
			left = append(left, fact("All materials", profitDiv(q.Cost)))
		}
	}
	if c.Offer.Item != nil {
		left = append(left, buttons(button("Simulate", func() { vm.transferOffer(c, "Sandbox") }), button("Plan", func() { vm.transferOffer(c, "Plan") })))
		if len(c.Steps) > 0 {
			left = append(left, hint("Start with the listed item. Quality, sockets and Iron Runes are in Simulate → Bench."))
		}
	}
	left = append(left, buttons(button("Starting offers ↗", func() { vm.openOfferSearch(c, false) }), button("Finished offers ↗", func() { vm.openOfferSearch(c, true) })))
	if q.Complete && q.Coverage > 0 {
		left = append(left, heading("Resale scenarios"), fact("Lower · average · upper", profitDiv(q.Low)+" · "+profitDiv(q.Expected)+" · "+profitDiv(q.High)), fact("Expected profit", profitGain(q.Net)))
		if len(c.Outcomes) > 1 {
			left = append(left, fact("Rolls covering costs", fmt.Sprintf("%.2f%%", q.BreakEven*100)), fact("Rolls losing money", fmt.Sprintf("%.2f%%", q.Loss*100)), fact("Rolls with price support", fmt.Sprintf("%.2f%%", q.Coverage*100)), hint("Roll odds use estimated asking prices. They cannot predict whether an item will sell."))
		}
		left = append(left, fact("Worst modeled loss", profitDiv(q.WorstLoss)))
		if c.Before.Supported {
			left = append(left, fact("Sell unchanged · estimated profit", profitGain(c.Before.Fair-l.Divine)))
			if len(c.Steps) > 0 {
				left = append(left, fact("Extra profit from crafting", profitGain(q.Net-c.Before.Fair+l.Divine)))
			}
		}
	}
	left = append(left, hint("Lower and upper values weight the comparable asking ranges. Unpriced outcomes assume zero recovery. Actual sales can be lower or take longer."))

	right := []formRow{heading("Item comparison")}
	if c.Projected != nil {
		next := price.CandidateSummary(c.Projected, price.Deps{})
		label := "After preparation"
		if len(c.Steps) == 0 {
			label = "Unchanged"
		} else if len(c.Outcomes) > 1 {
			label = "Example roll · midpoint of its tier"
		}
		right = append(right, summaryTile(next, label))
		right = append(right, vm.totalsRows(l.Item, next, &s.normalized, "Before", "After")...)
		for _, m := range next.Mods {
			if !slices.ContainsFunc(l.Item.Mods, func(x price.ItemMod) bool { return x.Text == m.Text && x.Domain == m.Domain }) {
				right = append(right, callout("Added · "+m.Text))
			}
		}
	}
	right = append(right, heading("Comparable asks"))
	if len(c.Outcomes) > 1 {
		right = append(right, hint(fmt.Sprintf("%d weighted modifier outcomes. The item above illustrates one draw. Costs and profits use all draws.", len(c.Outcomes))))
	}
	for _, o := range c.Outcomes {
		if o.Item == c.Projected && len(c.Steps) > 0 {
			right = append(right, offerPeerRows("After this example", o.Market, check.At)...)
			break
		}
	}
	right = append(right, offerPeerRows("Before crafting", c.Before, check.At)...)
	right = append(right, heading("Verify before buying"), hint("Confirm the seller's current ask, item level, open slots and exact rolls. Recheck if the listing, comparable offers or material costs changed."))
	if vm.refreshOffers == nil || vm.res == nil || vm.res.Item == nil || vm.res.Item.Class != s.applied.Class {
		right = append(right, hint("Refresh rereads recent offers. Reimport manual comparisons if the prices have changed."))
	}
	return left, right
}

func offerPeerRows(label string, b price.Benchmark, at time.Time) []formRow {
	if !b.Supported {
		return []formRow{hint(strings.TrimSpace(label + " · " + b.Reason))}
	}
	out := []formRow{fact(label, fmt.Sprintf("%d sellers · %s confidence", b.Near, b.Confidence))}
	for _, l := range b.Peers[:min(5, len(b.Peers))] {
		age := "Age unknown"
		if !l.Indexed.IsZero() {
			age = "Listed " + ageShort(max(0, at.Sub(l.Indexed))) + " ago"
		}
		if l.Item != nil && l.Item.Name != "" {
			age = l.Item.Name + " · " + age
		}
		out = append(out, fact(age, profitDiv(l.Divine)))
	}
	return out
}

// A preview has no project store, price-search callback or live item identity.
func (vm *viewModel) transferOffer(c profit.Choice, page string) {
	s := &vm.desk.finder
	if s.report == nil || vm.openOffer == nil || c.Offer.Item == nil {
		return
	}
	finder, report := s.provider, s.report
	it := *c.Offer.Item
	it.Raw, it.Note = "", nil
	it.Mods = slices.Clone(it.Mods)
	for i := range it.Mods {
		m := &it.Mods[i]
		m.Tags = slices.Clone(m.Tags)
		m.Ranges = slices.Clone(m.Ranges)
		m.Values = slices.Clone(m.Values)
		m.PrintedRanges = slices.Clone(m.PrintedRanges)
		m.PrintedValues = slices.Clone(m.PrintedValues)
	}
	it.Properties = maps.Clone(it.Properties)
	r := &price.Result{Item: &it, League: report.League, Rates: report.Rates, EstimatedAt: report.At, Mine: c.Offer.Listing.Item, Confidence: c.Before.Confidence}
	if c.Before.Supported {
		r.Headline = price.Amount{Value: c.Before.Fair, Unit: price.UnitDivine}
		r.Basis = price.BasisSimilar
		r.Compared = c.Before.Peers
		r.Listings = c.Before.Near
	}
	r.Cautions = []string{"Listing copy · " + profitDiv(c.Offer.Listing.Divine) + " asking. Recheck before spending."}
	f := make(chan *price.Result, 1)
	f <- r
	close(f)
	opts := Options{Stored: true, Opportunity: true, NoHistory: true, Workspace: page, League: r.League, Icons: vm.art.icons}
	if vm.desk.prefs.CachedArt {
		opts.Icons = vm.art.cached
	}
	opts.Targets = func(ctx context.Context, _ *price.Result) (TargetBackend, error) {
		engine := finder.Engine
		if engine == nil {
			e, err := htc.New()
			if err != nil {
				return nil, err
			}
			engine = e
		}
		return craft.NewTargetPlanner(ctx, craft.Inputs{Engine: engine, Item: &it, CurrencyCost: finder.Cost})
	}
	vm.openOffer(Check{Item: &it, Final: f, Options: opts})
}
