package ui

import (
	"fmt"
	"slices"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

// Keep the one-click budget independent of the manual editor, saved
// strategy limits and any active shortlist watch.
type quickProfit struct {
	manual, scanned, other bool
	budget                 string
	unit                   price.Unit
	index                  int
}

func (q *quickProfit) init(p deskPrefs) {
	b := p.ProfitBudget
	if b.IsZero() && p.ProfitRules != nil {
		f := p.ProfitRules
		b = price.Amount{Value: f.Budget, Unit: f.Units.Unit(f.Units.Budget)}
	}
	if b.Value <= 0 || !finite(b.Value) || !slices.Contains(unitOrder, b.Unit) {
		b = price.Amount{Value: 10, Unit: price.UnitExalted}
	}
	q.budget, q.unit = decimal(b.Value), b.Unit
}

func (s *finderView) simpleProfit() bool {
	return !s.quick.manual && !s.browsing && !s.custom
}

func (q quickProfit) amount() (price.Amount, error) {
	n, u, err := readCurrency(q.budget)
	if err != nil || n <= 0 {
		return price.Amount{}, fmt.Errorf("Enter a budget above zero, such as 10 ex or 2 chaos.")
	}
	if u == "" {
		u = q.unit
	}
	return price.Amount{Value: n, Unit: u}, nil
}

func (q quickProfit) rules(shortlist []profit.Criteria) (profit.Filters, error) {
	b, err := q.amount()
	if err != nil {
		return profit.Filters{}, err
	}
	f := profit.Default()
	f.Budget, f.Units.Default = b.Value, b.Unit
	f.MinProfit, f.MinROI = 0, 0
	if len(shortlist) > 0 {
		f.Criteria, f.Others = shortlist[0], slices.Clone(shortlist[1:])
	}
	return f, nil
}

func (vm *viewModel) quickProfitRows() ([]formRow, []formRow) {
	s := &vm.desk.finder
	q := &s.quick
	budget := price.Amount{Value: s.applied.Budget, Unit: s.applied.Units.Default}
	busy := vm.desk.job != ""
	var left []formRow
	if busy {
		left = []formRow{fact("Budget", amountText(budget.Value, budget.Unit)), hint("Comparing listings, crafting costs and exchange orders. You can leave this scan running.")}
	} else {
		scan := func() { vm.scanProfit(false) }
		entry := field("Budget for one deal · item and materials", &q.budget, "10")
		entry.submit = scan
		if q.scanned && s.report != nil {
			// Remove stale actions as soon as the spend limit changes.
			// Let the native entry finish editing before replacing it.
			entry.edit = func(text string) {
				before, _ := q.amount()
				q.budget = text
				after, _ := q.amount()
				if (before == budget) != (after == budget) && vm.post != nil {
					vm.post(vm.redraw)
				}
			}
		}
		var units []formButton
		for i, u := range unitOrder {
			units = append(units, formButton{[]string{"Divine", "Exalted", "Chaos"}[i], func() {
				if n, _, err := readCurrency(q.budget); err == nil && n > 0 {
					q.budget = decimal(n)
				}
				q.unit = u
				vm.redraw()
			}, q.unit == u})
		}
		left = []formRow{heading("Spending limit"), buttons(units...), entry, primary("I want to make money", scan),
			buttons(button("Manual search", func() {
				q.manual = true
				vm.desk.problem = ""
				vm.redraw()
			}))}
	}

	r := s.report
	if busy && r == nil {
		r = s.preview
	}
	if !q.scanned || r == nil {
		if busy {
			return left, []formRow{heading("Looking for opportunities…"), hint("The best estimate will appear here as prices come in.")}
		}
		return append(left, hint("Scanning never travels or spends currency.")), []formRow{heading("Find the best deal"), hint("Scan for items to buy and upgrade. Your saved searches are included."),
			hint("Items are ranked by estimated profit after costs. Exchange orders and price estimates appear separately. You decide what to buy.")}
	}
	if !busy {
		if current, e := q.amount(); e != nil || current != budget {
			return left, []formRow{heading("Budget changed"), hint("Scan again to compare deals at the new limit.")}
		}
	}
	if expired(r) {
		return left, []formRow{heading("Prices expired"), hint("Run a new scan for current deals.")}
	}
	options := r.Ranked(budget)
	money := reportMoney(r, budget.Unit)
	if !busy {
		if r.Coverage.Problem != "" {
			left = append(left, warning(r.Coverage.Problem))
		} else if (r.Partial || r.Coverage.Incomplete()) && len(options) == 0 {
			left = append(left, hint("Partial scan. Only the offers read so far were compared."))
		}
	}
	if len(options) == 0 {
		if busy {
			return left, []formRow{heading("Comparing prices…"), hint("Waiting for a profitable match within your budget.")}
		}
		right := []formRow{heading("No clear profit found"), hint("Keep your currency for now. No option with enough price evidence cleared the costs within this budget.")}
		if r.Markets.Problem != "" {
			right = append(right, warning(r.Markets.Problem))
		}
		return left, right
	}
	if busy {
		q.index = 0
	} else {
		rows, chosen := vm.profitRanking(options, money)
		left, options = append(left, rows...), chosen
	}
	label := "Best estimated profit"
	if busy {
		label = "Early estimate · still checking"
	} else if q.index > 0 {
		label = fmt.Sprintf("Est. profit · #%d of %d", q.index+1, len(options))
	}
	o := options[q.index]
	var right []formRow
	gain := label + " · " + money.gain(o.Gain)
	if lead := o.Market; lead != nil {
		right = vm.marketPlan(*lead, r, money, !busy && len(o.Buy) == 0, callout(gain+" · "+profitROI(lead.ROI)))
		if !busy && len(o.Buy) > 0 {
			var actions []formRow
			if len(o.Buy) == 1 {
				if info := listingDetails(o.Buy[0]); info != "" {
					actions = append(actions, hint(info))
				}
			}
			for _, l := range o.Buy {
				label := originalAsk(l, money)
				if len(o.Buy) > 1 {
					label = l.Item.Name + " · " + label
				}
				action := buttons(vm.buyButton(r, l, label))
				if len(o.Buy) == 1 {
					action.kind = "primary"
				}
				actions = append(actions, action)
			}
			actions = append(actions, travelHint())
			right = slices.Insert(right, 2, actions...)
		}
		switch {
		case lead.CheckedAsks:
			right = append(right, hint("Checked against at least three sellers per item. Allow for gold and access costs."))
		case lead.Forge != nil || lead.Rings != nil:
			right = append(right, hint("Index estimate. Check availability and rolls. Gold and access cost extra."))
		default:
			right = append(right, fact("Estimated proceeds", money.amount(lead.Proceeds)), hint("Based on six hours of trades, with 10% off resale. Orders may never fill. Gold costs extra."))
		}
	} else {
		right = append([]formRow{callout(gain)}, vm.quickListing(o.Listing, money, !busy)...)
	}
	if !busy {
		status := r.League + " · " + r.At.Local().Format("15:04")
		if r.Partial || r.Coverage.Incomplete() {
			status += " · Partial scan"
		}
		right = append(right, hint(status))
	}
	return left, right
}

func (vm *viewModel) quickListing(c *profit.Choice, money profitMoney, interactive bool) []formRow {
	s := &vm.desk.finder
	l, q := c.Offer.Listing, c.Quote
	ask := money.amount(l.Divine)
	if l.Amount > 0 && price.Unit(l.Currency) != money.unit && slices.Contains(unitOrder, price.Unit(l.Currency)) {
		ask = amountText(l.Amount, price.Unit(l.Currency)) + " · " + ask
	}
	caption := c.Action()
	if len(c.Steps) > 0 && c.Conditional() {
		caption = "Start with " + caption
	}
	out := []formRow{summaryTile(l.Item, caption)}
	label := "Buy"
	if l.Stack > 1 {
		label = "Buy all " + count(l.Stack)
	}
	out = append(out, fact(label, ask))
	if interactive && c.Offer.InstantBuyout() && !c.Offer.EvidenceOnly {
		if info := listingDetails(l); info != "" {
			out = append(out, hint(info))
		}
		buy := vm.buyButton(s.report, l, originalAsk(l, money))
		out = append(out, primary(buy.label, buy.action), travelHint(), buttons(button("Inspect", func() { vm.inspectProfitChoice(c) })))
	}
	out = money.appendSteps(out, c.Steps)
	if c.Conditional() {
		out = append(out, hint("Recheck after the first steps. Further materials depend on the roll."), fact("Average spend", money.amount(q.Investment)))
	}
	out = append(out, fact("Maximum spend", money.amount(l.Divine+q.MaxCost)), fact("Estimated resale", money.amount(q.Low)))
	if c.Paths() > 1 {
		out = append(out, warning(fmt.Sprintf("Random craft · %s chance of a loss. Estimates average the possible outcomes. Inspect the steps before crafting.", targetChance(q.Loss))))
	}
	out = append(out, hint(fmt.Sprintf("Based on %d or more close sellers. Check the listing and competing rolls.", q.Sellers)))
	if interactive && !c.Offer.InstantBuyout() {
		out = append(out, buttons(button("Inspect", func() { vm.inspectProfitChoice(c) }), button("Trade site ↗", func() { vm.openOfferSearch(*c, false) })))
	}
	return out
}

func (vm *viewModel) inspectProfitChoice(c *profit.Choice) {
	s := &vm.desk.finder
	s.selected = c
	s.normalized, s.research, s.compareRoutes = false, false, false
	vm.redraw()
}
