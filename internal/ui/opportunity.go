package ui

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/gamedata"
	"pricerth/internal/htc"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/profit"
)

func profitDiv(v float64) string  { return numfmt.Num(v, 4) + " div" }
func profitGain(v float64) string { return (profitMoney{price.UnitDivine, 1}).gain(v) }
func profitROI(v float64) string  { return fmt.Sprintf("%+.1f%%", v*100) }

// Even an idle, pinned window must retire old advice. The UI thread
// verifies which snapshot is still open before clearing a selection.
func (vm *viewModel) expireAt(at time.Time) {
	d := &vm.desk
	if at.IsZero() || d.priceExpiry.Equal(at) || vm.workCtx == nil || vm.post == nil {
		return
	}
	if d.stopExpiry != nil {
		d.stopExpiry()
	}
	d.priceExpiry = at
	ctx, cancel := context.WithDeadline(vm.workCtx, at)
	d.stopExpiry = cancel
	post := vm.post
	context.AfterFunc(ctx, func() {
		if ctx.Err() != context.DeadlineExceeded {
			return
		}
		post(func() {
			if !d.priceExpiry.Equal(at) {
				return
			}
			if g := vm.offerGuide; g != nil && g.expires.Equal(at) && vm.target.selectedCount() == 0 {
				s := &d.sim
				if s.recommended != nil && s.selected == s.recommended {
					s.selected = nil
					s.omen = ""
				}
				s.recommended = nil
				s.caution = "Prices have expired. Refresh Profit Maker before following this suggestion."
			}
			if d.open && (d.page == profitPage || vm.offerGuide != nil) {
				vm.redraw()
			}
		})
	})
}

func expired(r *profit.Report) bool {
	return r == nil || !r.Expires.IsZero() && !time.Now().Before(r.Expires) || time.Since(r.At) >= price.ResultTTL
}

func (vm *viewModel) profitCards() []formRow {
	s := &vm.desk.finder
	money := s.money()
	r := s.report
	if r == nil {
		return nil
	}
	hasMarket := len(r.Markets.Leads) > 0 && !expired(r)
	if hasMarket && s.showMarket && !s.diagnostics && vm.desk.job == "" {
		return vm.marketRows(r, true)
	}
	title := s.applied.Label()
	if len(r.Presets) > 0 {
		title = count(len(r.Presets)) + " presets"
	} else if len(s.applied.Others) > 0 {
		title = count(1+len(s.applied.Others)) + " searches"
	}
	target := formatNum(s.applied.MinROI*100) + "% return"
	if s.applied.MinProfit > 0 {
		target = money.amount(s.appliedLimits().MinProfit) + " and " + target
	}
	out := []formRow{heading(fmt.Sprintf("%s · %d checked", title, r.Checked)), hint(fmt.Sprintf("%s · %s · %d asks · min %s", r.League, r.At.Local().Format("15:04"), r.Offered, target))}
	if money.unit != price.UnitDivine {
		out = append(out, hint("Scan rate · 1 div ≈ "+money.amount(1)))
	}
	if note := r.Coverage.Summary(); note != "" {
		if r.Coverage.Incomplete() && r.Coverage.Returned > 0 {
			note = "Partial · " + note
		}
		if r.Coverage.Fetched == 0 && r.Checked > 0 {
			note = "No new offers read. Showing recent offers and imports."
		}
		out = append(out, hint(note))
		if r.Coverage.Problem != "" {
			out = append(out, warning(r.Coverage.Problem))
		}
	}
	if !r.Partial && r.Checked > 0 && !slices.ContainsFunc(r.Results, func(c profit.Choice) bool { return c.Group == profit.Recommended }) {
		if slices.ContainsFunc(r.Results, func(c profit.Choice) bool { return c.Group == profit.Lead }) {
			out = append(out, hint("Leads show gaps in asking prices. Verify the resale value before spending."))
		} else if slices.ContainsFunc(r.Results, func(c profit.Choice) bool { return c.Group == profit.Missing }) {
			out = append(out, hint("No verified profit yet. Inspect a match to check comparable prices or research a finish."))
		} else if len(r.Results) > 0 {
			out = append(out, hint("Only higher-risk opportunities met the price targets."))
		}
	}
	if len(r.Presets) > 0 && vm.desk.job == "" {
		details := "Scan details"
		if s.diagnostics {
			details = "‹ Back to results"
		}
		options := []formButton{button(details, func() { s.diagnostics = !s.diagnostics; vm.redraw() })}
		if hasMarket && !s.diagnostics {
			options = append(options, button("Market leads · "+count(len(r.Markets.Leads)), func() { s.showMarket = true; vm.redraw() }))
		}
		out = append(out, buttons(options...))
		if s.diagnostics {
			if r.Markets.Problem != "" {
				out = append(out, hint(r.Markets.Problem))
			} else if r.Markets.Checked > 0 {
				out = append(out, fact("Exchange routes checked", count(r.Markets.Checked)))
			}
			if r.Markets.RecipeNote != "" {
				out = append(out, hint(r.Markets.RecipeNote))
			}
			if r.Markets.ForgeNote != "" {
				out = append(out, hint(r.Markets.ForgeNote))
			}
			return append(out, presetRows(r.Presets)...)
		}
	}
	if r.Partial {
		text := "Scan paused"
		if r.Skipped == 0 {
			text = "All offers checked"
		}
		if vm.desk.job != "" {
			text = fmt.Sprintf("Evaluating %d of %d offers", r.Checked, r.Checked+r.Skipped)
		}
		out = append(out, hint(text))
	}
	if r.Stale > 0 {
		out = append(out, hint(plural(r.Stale, "outdated offer", "outdated offers")+" excluded."))
	}
	if r.OverBudget+r.Filtered > 0 {
		out = append(out, hint(fmt.Sprintf("%d over budget · %d outside filters", r.OverBudget, r.Filtered)))
	}
	if r.Skipped > 0 && vm.desk.job == "" {
		if !expired(r) {
			out = append(out, buttons(button("Resume scan · "+count(r.Skipped)+" remaining", vm.moreOffers)))
		}
	}
	if r.Below > 0 {
		out = append(out, hint(plural(r.Below, "offer below your targets", "offers below your targets")))
	}
	if expired(r) {
		return append(out, warning("Prices expired. Refresh for current opportunities."), buttons(button(vm.refreshLabel(), func() { vm.scanProfit(true) }), button("Trade site", vm.openProfitSearch)))
	}
	controls := []formButton{button("Trade site", vm.openProfitSearch), button(vm.refreshLabel(), func() { vm.scanProfit(true) }), button("Sort · "+s.order, func() { s.sort = !s.sort; vm.redraw() })}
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
	for _, g := range []string{profit.Recommended, profit.Lead, profit.Risk, profit.Missing} {
		n := 0
		for _, v := range r.Results {
			if v.Group == g {
				n++
				if s.group == g {
					offers = append(offers, v)
				}
			}
		}
		if n == 0 && g == profit.Lead {
			continue
		}
		label := g
		if vm.desk.prefs.Large || vm.desk.prefs.Width > 0 && vm.desk.prefs.Width < 1050 {
			switch g {
			case profit.Recommended:
				label = "Top picks"
			case profit.Risk:
				label = "Riskier"
			case profit.Missing:
				label = "Unproven"
			}
		}
		groups = append(groups, formButton{label + " " + count(n), func() { s.group = g; s.offset = 0; vm.redraw() }, s.group == g})
	}
	if len(groups) > 3 {
		out = append(out, buttons(groups[:2]...), buttons(groups[2:]...))
	} else {
		out = append(out, buttons(groups...))
	}
	if len(offers) == 0 {
		if r.Checked == 0 && r.Coverage.Problem != "" {
			return append(out, hint("Try again after the service recovers, or use Import offers."))
		}
		if r.Checked == 0 && r.Filtered > 0 {
			return append(out, hint("No starting items passed. Reduce the required totals or try another price range."))
		}
		if r.Checked == 0 && r.OverBudget > 0 {
			return append(out, hint("The available purchases exceed your budget. Try another item type or a higher limit."))
		}
		if r.Offered == 0 && r.Checked == 0 {
			return append(out, hint("No recent offers for this search. Check a matching item or add a candidate and comparable listings with Import offers."))
		}
		if r.Below > 0 && len(r.Results) == 0 {
			return append(out, hint("No offer meets both targets. Try a different base or adjust the minimums."))
		}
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
	for i, c := range offers[s.offset:min(len(offers), s.offset+per)] {
		l, q := c.Offer.Listing, c.Quote
		inspect := func() { vm.inspectProfitChoice(&c) }
		description := c.Action()
		if c.Conditional() {
			description = "First · " + description
		}
		if len(c.Steps) == 0 && !q.Complete {
			description = fmt.Sprintf("%d of 3 close sellers for the starting item", min(c.Before.Near, 3))
			if c.Before.Near >= 3 || l.Item.Uncertain {
				description = "Check eligibility"
			}
		}
		if l.Stack > 1 {
			description = fmt.Sprintf("%d items · %s each · %s", l.Stack, money.amount(l.Divine/float64(l.Stack)), description)
		}
		gear := summaryTile(l.Item, description)
		gear.tiles[0].slot = i + 1
		gear.tiles[0].press = inspect
		out = append(out, gear)
		if len(r.Presets) > 0 {
			out = append(out, hint(r.Presets[c.Offer.Preset].Name))
		}
		if c.Group == profit.Lead {
			out = append(out, money.leadFacts(c)...)
		} else if q.Complete && q.Coverage > 0 {
			evidence := fmt.Sprintf("%d+ close sellers · resale depends on a buyer", q.Sellers)
			if c.Paths() > 1 {
				evidence = fmt.Sprintf("Random craft · %s meet both targets · %s lose money · %d+ sellers", targetChance(min(1, q.Target)), targetChance(min(1, q.Loss)), q.Sellers)
			}
			priceRow := fact("Asking price", money.amount(l.Divine))
			if c.Group == profit.Recommended && !expired(r) {
				priceRow = fact("Ask · buy at most", money.amount(l.Divine)+" · "+money.ceiling(q.MaxBuy))
			}
			out = append(out, fact("Net profit · return", money.gain(q.Conservative)+" · "+profitROI(q.ROI)), priceRow, fact("Max investment · low resale", money.amount(l.Divine+q.MaxCost)+" · "+money.amount(q.Low)), hint(evidence))
		} else {
			out = append(out, fact("Asking price", money.amount(l.Divine)))
		}
		if c.Group != profit.Recommended {
			out = append(out, warning(c.Reason))
		}
		bs := []formButton{button("Inspect", inspect)}
		if c.Offer.Item != nil && !c.Offer.PreparationOnly {
			bs = append(bs, button("Simulate", func() { vm.transferOffer(c, "Sandbox") }))
		}
		if c.Offer.InstantBuyout() && !c.Offer.EvidenceOnly && !expired(r) && c.Group == profit.Recommended {
			bs = append(bs, vm.buyButton(r, l, ""))
		} else {
			bs = append(bs, button("Trade site", func() { vm.openOfferSearch(c, false) }))
		}
		out = append(out, buttons(bs...))
	}
	return out
}

func (vm *viewModel) openOfferSearch(c profit.Choice, finished bool) {
	s := &vm.desk.finder
	if s.report == nil {
		return
	}
	if c.Offer.MarketURL != "" && !finished {
		vm.browseProfit(c.Offer.MarketURL)
		return
	}
	it := c.Offer.Item
	if finished {
		it = c.Projected
	}
	f := s.report.FiltersFor(c.Offer, s.appliedLimits())
	if rules := f.Searches(); c.Offer.Search >= 0 && c.Offer.Search < len(rules) {
		f.Criteria = rules[c.Offer.Search]
	}
	if t := c.Offer.Listing.Item; t != nil {
		f.Class = t.Class
		f.Base = t.BaseType
		f.Rarity = t.Rarity
		if t.Rarity == "Unique" {
			f.Name = t.Name
		}
	}
	vm.browseProfit(profit.TradeURL(s.report.League, f, it))
}

func (money profitMoney) appendSteps(left []formRow, steps []profit.Step) []formRow {
	number := 0
	for i, step := range steps {
		label := step.Material
		if label == "" {
			label = step.Name
		}
		if step.Count > 1 {
			label = fmt.Sprintf("%d × %s", step.Count, label)
		}
		amt := "Unknown"
		if step.Known {
			amt = money.amount(step.Cost)
		}
		if step.UpperBound {
			label = "Up to " + label
		}
		if i > 0 && strings.HasPrefix(steps[i-1].Material, "Omen of ") {
			label = "     Then use " + label
		} else {
			number++
			if strings.HasPrefix(step.Material, "Omen of ") {
				label = "Activate " + label
			}
			label = fmt.Sprintf("%d. %s", number, label)
		}
		left = append(left, fact(label, amt))
	}
	return left
}

func (vm *viewModel) opportunityRows(c profit.Choice) ([]formRow, []formRow) {
	s := &vm.desk.finder
	money := s.money()
	check, q, l := s.report, c.Quote, c.Offer.Listing
	filter := check.FiltersFor(c.Offer, s.appliedLimits())
	caption := "Listed for " + money.amount(l.Divine)
	if original := price.Unit(l.Currency); l.Amount > 0 && original != money.unit && slices.Contains(unitOrder, original) {
		caption = "Listed for " + fmtNum(l.Amount, 6) + " " + shortUnit(original) + " ≈ " + money.amount(l.Divine)
	}
	if l.Stack > 1 {
		caption += fmt.Sprintf(" for %d · %s each", l.Stack, money.amount(l.Divine/float64(l.Stack)))
	}
	if c.Offer.Origin != "" && !c.Offer.Seen.IsZero() {
		caption += " · " + c.Offer.Origin + " " + c.Offer.Seen.Local().Format("15:04")
	}
	left := []formRow{buttons(button("‹ Results", func() { s.selected = nil; vm.redraw() }), button(vm.refreshLabel(), func() { vm.scanProfit(true) })), summaryTile(l.Item, caption)}
	if expired(check) {
		left = append(left, warning("Prices expired. Refresh for current opportunities."))
		return left, []formRow{heading("Comparison expired"), hint("Choose Refresh asks or Recheck cache. For imports, confirm the new asking price and paste the item again.")}
	}
	if c.Offer.InstantBuyout() && !c.Offer.EvidenceOnly && c.Group == profit.Recommended {
		left = append(left, buttons(vm.buyButton(check, l, originalAsk(l, money))), travelHint())
	}
	if l.Stock > 0 {
		left = append(left, fact("Available · minimum trade", fmt.Sprintf("%d in stock · %d per lot", l.Stock, l.Stack)), hint("Profit assumes one complete lot. Check the exchange before trading."))
	}
	if len(check.Presets) > 0 {
		left = append(left, hint(check.Presets[c.Offer.Preset].Name))
	}
	left = append(left, buttons(button("Save as preset", func() { s.loadStrategy(s.forEditing(profit.FromChoice(c, filter)), false); vm.redraw() })))
	paths := c.Paths()
	if len(filter.Finish) > 0 && q.Complete && paths > 1 {
		left = append(left, fact("Chance of finished targets", targetChance(min(q.GoalChance, 1))))
	}
	action := c.Action()
	steps, after := c.ExamplePath()
	if len(c.Steps) == 0 && !q.Complete {
		action = "Check eligibility"
	}
	left = append(left, heading(action))
	if c.Group == profit.Recommended {
		left = append(left, callout(c.Reason))
	} else {
		left = append(left, warning(c.Reason))
	}
	if c.Group == profit.Lead {
		left = append(left, money.leadFacts(c)...)
		left = append(left, fact("Gap if resale is 25% lower", money.gain(.75*q.Low-q.Investment)))
	} else if q.Complete && q.Coverage > 0 {
		left = append(left, fact("Conservative profit", money.gain(q.Conservative)+" · "+profitROI(q.ROI)), fact("Buy at most for both targets", money.ceiling(q.MaxBuy)), fact("Maximum investment", money.amount(l.Divine+q.MaxCost)))
		if paths > 1 {
			left = append(left, fact("Rolls meeting both targets", targetChance(min(1, q.Target))))
		} else if c.Group == profit.Recommended {
			left = append(left, fact("Estimated resale · low", money.amount(q.Low)))
		}
		if c.Group != profit.Recommended {
			left = append(left, hint("The ceiling is theoretical. This route fails at least one check."))
		}
	}
	if c.Limited {
		left = append(left, hint("Best found so far. Some continuations were not searched."))
	}
	if len(c.Steps) > 0 {
		label := "Steps · cost"
		if c.Conditional() {
			label = "Example path · check after each roll"
		}
		left = append(left, heading(label))
		left = money.appendSteps(left, steps)
		if q.Known {
			if math.Abs(q.Cost-q.MaxCost) > 1e-8 {
				left = append(left, fact("Average materials", money.amount(q.Cost)), fact("Maximum materials", money.amount(q.MaxCost)))
			} else {
				left = append(left, fact("Total materials", money.amount(q.MaxCost)))
			}
		}
	}
	if c.Offer.PreparationOnly {
		left = append(left, hint("Merged rolls allow quality, sockets and runes. Individual affixes cannot be verified for the simulator."))
	} else if c.Offer.Item != nil {
		left = append(left, buttons(button("Simulate", func() { vm.transferOffer(c, "Sandbox") }), button("Plan", func() { vm.transferOffer(c, "Plan") })))
		if len(c.Steps) > 0 && c.Group == profit.Recommended && !expired(check) {
			left = append(left, hint("Simulate selects the first step. After each roll, it checks whether to continue or sell the copy."))
		}
	}
	var researchRows []formRow
	if c.Offer.Item != nil {
		probe := func(item *parser.Item) {
			vm.scanWith(true, &profit.Probe{Criteria: profit.Criteria{Class: item.Class, Base: l.Item.BaseType}, Example: item})
		}
		actions := []formButton{button("Check starting prices", func() { probe(c.Offer.Item) })}
		if c.Projected != nil && len(c.Steps) > 0 {
			actions = append(actions, button("Check finished prices", func() { probe(c.Projected) }))
		}
		left = append(left, buttons(actions...))
		if cap := price.Capacity(l.Item); cap.QualityRoom+cap.EmptySockets+cap.SocketRoom > 0 && len(filter.Sequence) == 0 && (filter.Quality || filter.Sockets || filter.Runes) {
			left = append(left, buttons(formButton{"Research finishes", func() { s.research = !s.research; s.finishOffset = 0; vm.redraw() }, s.research}))
			if s.research {
				researchRows = vm.finishRows(c, probe)
			}
		}
	} else if l.Item != nil && !l.Item.Uncertain {
		left = append(left, buttons(button("Check comparable prices", func() {
			vm.scanWith(true, &profit.Probe{Criteria: profit.ResaleCriteria(l.Item), Finished: true, AsIs: true})
		})))
	}
	search := []formButton{button("Starting offers ↗", func() { vm.openOfferSearch(c, false) })}
	if len(c.Steps) > 0 && c.Projected != nil {
		search = append(search, button("Finished offers ↗", func() { vm.openOfferSearch(c, true) }))
	}
	left = append(left, buttons(search...))
	if q.Complete && q.Coverage > 0 {
		left = append(left, branchRows(c)...)
		left = append(left, heading("Resale scenarios"), fact("Lower · average · upper", money.amount(q.Low)+" · "+money.amount(q.Expected)+" · "+money.amount(q.High)), fact("Expected profit", money.gain(q.Net)), fact("Profit if resale is 25% lower", money.gain(.75*q.Expected-q.Investment)))
		if paths > 1 {
			left = append(left, fact("Rolls covering costs", targetChance(min(1, q.BreakEven))), fact("Rolls losing money", targetChance(min(1, q.Loss))), fact("Rolls with price support", targetChance(min(1, q.Coverage))), hint("Roll odds use estimated asking prices. They cannot predict whether an item will sell."))
		}
		left = append(left, fact("Worst modeled loss", money.amount(q.WorstLoss)))
		if c.Before.Supported && len(c.Steps) > 0 {
			left = append(left, fact("Sell unchanged · estimated profit", money.gain(c.Before.Fair-l.Divine)), fact("Extra profit from crafting", money.gain(q.Net-c.Before.Fair+l.Divine)))
		}
	}
	left = append(left, hint("Lower and upper values weight the comparable asking ranges. Unpriced outcomes assume zero recovery. Actual sales can be lower or take longer."))

	if len(researchRows) > 0 {
		return left, researchRows
	}
	right := []formRow{heading("Item comparison")}
	if len(c.Steps) == 0 && len(c.Before.Peers) > 0 {
		peer := c.Before.Peers[0]
		right = append(right, summaryTile(peer.Item, "Cheapest close match · "+money.amount(peer.Divine)+" asking"))
		right = append(right, vm.totalsRows(l.Item, peer.Item, &s.normalized, "Offer", "Peer")...)
	} else if c.Projected != nil {
		next := c.ProjectedSummary()
		label := "After preparation"
		if paths > 1 {
			label = "Example roll · midpoint of its tier"
		}
		right = append(right, summaryTile(next, label))
		right = append(right, vm.totalsRows(l.Item, next, &s.normalized, "Before", "After")...)
		for _, line := range addedLines(l.Item, next) {
			right = append(right, callout("Added · "+line))
		}
	}
	if len(c.Alternatives) > 1 {
		right = append(right, buttons(formButton{"Compare " + count(len(c.Alternatives)) + " finishes", func() { s.compareRoutes = !s.compareRoutes; vm.redraw() }, s.compareRoutes}))
		if s.compareRoutes {
			for _, a := range c.Alternatives {
				right = append(right, hint(a.Action), fact("Materials · low ask · net", money.amount(a.Cost)+" · "+money.amount(a.Resale)+" · "+money.gain(a.Profit)))
			}
		}
	}
	right = append(right, heading("Comparable asks"))
	if paths > 1 {
		right = append(right, hint(fmt.Sprintf("%d weighted modifier outcomes. The item above illustrates one draw. Costs and profits use all draws.", paths)))
	}
	if len(c.Steps) > 0 && (after.Supported || c.Group == profit.Lead) {
		right = append(right, money.offerPeerRows("After crafting", after, check.At)...)
	}
	right = append(right, money.offerPeerRows("Before crafting", c.Before, check.At)...)
	if len(filter.Others) > 0 {
		var labels []string
		for i, rule := range filter.Searches() {
			if rule.Matches(l.Item) {
				labels = append(labels, fmt.Sprintf("%d. %s", i+1, rule.Label()))
			}
		}
		if len(labels) > 0 {
			right = append(right, heading("Matched searches"), hint(strings.Join(labels, " · ")))
		}
	}
	right = append(right, heading("Verify before buying"), hint("Confirm the seller's current ask, item level, open slots and exact rolls. Recheck if the listing, comparable offers or material costs changed."))
	if len(check.Presets) > 0 {
		right = append(right, hint("Scan again refreshes the presets. Use the price checks here for this item only."))
	} else if vm.freshSearch(s.applied) && len(s.applied.Others) > 0 {
		right = append(right, hint("Refresh asks repeats the current item check. Other searches still use local offers."))
	} else if !vm.freshSearch(s.applied) {
		right = append(right, hint("Recheck cache reads recent offers only. Reimport manual comparisons if their prices have changed."))
	}
	return left, right
}

// Show the first point where the player's choice depends on the roll.
func branchRows(c profit.Choice) []formRow {
	out := c.Outcomes
	for len(out) == 1 && out[0].Next != nil {
		out = out[0].Next.Outcomes
	}
	if len(out) < 2 {
		return nil
	}
	var sell, more, missing float64
	for _, o := range out {
		switch {
		case o.Next != nil:
			more += o.Probability
		case o.Market.Supported:
			sell += o.Probability
		default:
			missing += o.Probability
		}
	}
	if more == 0 && missing == 0 {
		return nil
	}
	rows := []formRow{heading("After the first random roll")}
	for _, v := range []struct {
		label  string
		chance float64
	}{{"Sell at this point", sell}, {"Continue crafting", more}, {"Stop for missing prices", missing}} {
		if v.chance > 0 {
			rows = append(rows, fact(v.label, targetChance(min(v.chance, 1))))
		}
	}
	return rows
}

func (money profitMoney) offerPeerRows(label string, b price.Benchmark, at time.Time) []formRow {
	var out []formRow
	if !b.Supported {
		out = []formRow{hint(strings.TrimSpace(label + " · " + b.Reason))}
	} else {
		out = []formRow{fact(label, fmt.Sprintf("%d sellers · %s confidence", b.Near, b.Confidence))}
	}
	for _, l := range b.Peers[:min(5, len(b.Peers))] {
		age := "Age unknown"
		if !l.Indexed.IsZero() {
			age = "Listed " + ageShort(max(0, at.Sub(l.Indexed))) + " ago"
		}
		if l.Item != nil && l.Item.Name != "" {
			age = l.Item.Name + " · " + age
		}
		out = append(out, fact(age, money.amount(l.Divine)))
	}
	return out
}

// A preview has no project store, price-search callback or live item identity.
func (vm *viewModel) transferOffer(c profit.Choice, page string) {
	s := &vm.desk.finder
	if s.report == nil || vm.openOffer == nil || c.Offer.Item == nil || c.Offer.PreparationOnly {
		return
	}
	money := s.money()
	finder, report := s.provider, s.report
	filter := report.FiltersFor(c.Offer, s.appliedLimits())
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
	r.Cautions = []string{"Listing copy · " + money.amount(c.Offer.Listing.Divine) + " asking. Recheck before spending."}
	f := make(chan *price.Result, 1)
	f <- r
	close(f)
	view := vm.desk.prefs
	opts := Options{Stored: true, Opportunity: true, offerDisplay: &deskPrefs{Width: view.Width, Height: view.Height, Large: view.Large, Dim: view.Dim, CachedArt: view.CachedArt}, NoHistory: true, Workspace: page, League: r.League, Icons: vm.art.icons}
	if budget := filter.Budget; budget > 0 {
		opts.TargetBudget = max(0, budget-c.Offer.Listing.Divine)
	}
	if cap := filter.MaxCraft; cap > 0 && (opts.TargetBudget == 0 || opts.TargetBudget > cap) {
		opts.TargetBudget = cap
	}
	if c.Group == profit.Recommended && len(c.Steps) > 0 && !expired(report) {
		offer := c.Offer
		search := s.search.ForOffer(offer)
		instructions := c.Steps
		if len(filter.Sequence) > 0 {
			instructions, _ = c.ExamplePath()
		}
		opts.offerGuide = &offerGuide{money: money, expires: report.Expires, steps: slices.Clone(instructions), after: func(ctx context.Context, item *parser.Item, paid float64) ([]profit.Step, float64) {
			return search.After(ctx, offer, item, paid)
		}}
	}
	if vm.desk.prefs.CachedArt && vm.art.icons != nil {
		opts.Icons = gamedata.CachedIcons(vm.art.icons.Dir)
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

// These are spending thresholds only. Comparing with the market is an
// explicit step and never promotes the projected price into evidence.
func (vm *viewModel) finishRows(c profit.Choice, compare func(*parser.Item)) []formRow {
	s := &vm.desk.finder
	money := s.money()
	rows := []formRow{buttons(button("‹ Item comparison", func() { s.research = false; vm.redraw() })), heading("Research finishes"), hint("Cheapest materials first. Minimum resale is the price needed to clear your targets and beat any supported unchanged price. Check actual asks below.")}
	list := s.search.Finishes(c)
	if len(list) == 0 {
		return append(rows, hint("No preparation fits the finished totals and budget with the enabled materials."))
	}
	const per = 4
	if s.finishOffset >= len(list) {
		s.finishOffset = 0
	}
	start := s.finishOffset
	end := min(start+per, len(list))
	if len(list) > per {
		rows = append(rows, buttons(button("‹ Previous", func() { s.finishOffset = max(0, start-per); vm.redraw() }), button(fmt.Sprintf("%d–%d of %d   Next ›", start+1, end, len(list)), func() { s.finishOffset = end % len(list); vm.redraw() })))
	}
	for _, v := range list[start:end] {
		rows = append(rows, heading(v.Label))
		stats := []string{fmt.Sprintf("%d%% quality", v.Item.Quality), plural(v.Item.RuneSockets, "socket", "sockets")}
		totals := price.Totals(price.CandidateSummary(v.Item, price.Deps{}), false)
		for _, k := range []string{"Energy Shield", "Evasion Rating", "Armour", price.PropPhysicalDPS} {
			if n := totals[k]; n > 0 {
				stats = append(stats, decimal(n)+" "+k)
			}
		}
		rows = append(rows, hint(strings.Join(stats, " · ")))
		if v.Known {
			rows = append(rows, fact("Materials · minimum resale", money.amount(v.Cost)+" · "+money.amount(v.MinimumAsk)))
		} else {
			rows = append(rows, warning("Material price missing. Cannot check the budget."))
		}
		rows = append(rows, buttons(button("Compare this finish", func() { compare(v.Item) })))
	}
	return rows
}

func addedLines(before, after *price.ItemSummary) []string {
	type line struct{ domain, text string }
	count := map[line]int{}
	for _, m := range before.Mods {
		count[line{m.Domain, m.Text}]--
	}
	var added []line
	for _, m := range after.Mods {
		k := line{m.Domain, m.Text}
		count[k]++
		if count[k] == 1 {
			added = append(added, k)
		}
	}
	var out []string
	for _, k := range added {
		label := k.text
		if n := count[k]; n > 1 {
			label = fmt.Sprintf("%d × %s", n, label)
		}
		out = append(out, label)
	}
	return out
}

func (money profitMoney) leadFacts(c profit.Choice) []formRow {
	q := c.Quote
	return []formRow{
		fact("Potential gap · return", money.gain(q.Conservative)+" · "+profitROI(q.ROI)),
		fact("Buy + materials", money.amount(c.Offer.Listing.Divine)+" + "+money.amount(q.Cost)),
		fact("Lowest competing ask", money.amount(q.Low)),
	}
}

func presetRows(presets []profit.PresetResult) []formRow {
	rows := []formRow{heading("Results by preset"), hint("Each preset checks all available offers. Live counts include comparisons. Overlapping matches appear once in results.")}
	for _, p := range presets {
		rows = append(rows, heading(p.Name))
		scope := fmt.Sprintf("%d read live · %d checked", p.Coverage.Fetched, p.Checked)
		switch {
		case p.Coverage.Problem != "":
			rows = append(rows, warning(p.Coverage.Problem))
		case p.Coverage.Incomplete():
			scope += " · partial sample"
		}
		rows = append(rows, hint(scope))
		if p.Checked == 0 {
			continue
		}
		var counts []string
		for _, v := range []struct {
			n     int
			label string
		}{
			{p.Picks, "recommended"}, {p.Leads, "leads"}, {p.NeedStart, "weak starting prices"}, {p.NeedFinish, "missing craft evidence"}, {p.Below, "below targets"}, {p.Checked - p.Picks - p.Leads - p.NeedStart - p.NeedFinish - p.Below, "higher risk"},
		} {
			if v.n > 0 {
				counts = append(counts, fmt.Sprintf("%d %s", v.n, v.label))
			}
		}
		rows = append(rows, hint(strings.Join(counts, " · ")))
	}
	return rows
}
