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
	category               profit.Category
	menu                   string
	last                   *quickScan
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
	if p.ProfitCategory.Valid() {
		q.category = p.ProfitCategory
	}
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
	f.Category = q.category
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
	current, err := q.amount()
	busy := vm.desk.job != ""
	scan := q.last
	if scan != nil && s.league != "" && scan.League != s.league {
		scan = nil
	}
	early := scan == nil && busy && s.preview != nil
	if early {
		scan = summarizeScan(s.preview, current, q.category)
	}
	var left []formRow
	if busy {
		left = []formRow{fact("Scanning · "+q.category.Label(), amountText(current.Value, current.Unit)), hint("Comparing prices and crafting costs. You can leave this scan running.")}
	} else {
		run := func() { vm.scanProfit(false) }
		entry := field("Budget for one deal · item and materials", &q.budget, "10")
		entry.submit = run
		if scan != nil {
			// Remove stale actions as soon as the spend limit changes.
			// Let the native entry finish editing before replacing it.
			entry.edit = func(text string) {
				before, _ := q.amount()
				q.budget = text
				after, _ := q.amount()
				if (before == scan.Budget) != (after == scan.Budget) && vm.post != nil {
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
		left = []formRow{buttons(units...), entry}
		left = append(left, vm.categoryRows()...)
		actions := primary("I want to make money", run)
		actions.buttons = append(actions.buttons, button("Manual search", func() {
			q.manual = true
			q.menu = ""
			vm.desk.problem = ""
			vm.redraw()
		}))
		left = append(left, actions)
	}

	if scan == nil {
		if busy {
			return left, []formRow{heading("Looking for opportunities…"), hint("The best estimate will appear here as prices come in.")}
		}
		return append(left, hint("Scanning never travels or spends currency.")), []formRow{heading("Find the best deal"), hint("Scan all categories or choose one. Matching saved searches are included."),
			hint("Items are ranked by estimated profit after costs. Exchange orders and price estimates appear separately. You decide what to buy.")}
	}
	r := s.report
	live := q.scanned && r != nil && !early
	if !live {
		r = &profit.Report{Rates: scan.Rates, League: scan.League, At: scan.At}
	}
	interactive := live && !busy && !expired(r) && err == nil && current == scan.Budget && q.category == scan.Category
	money := reportMoney(r, scan.Budget.Unit)
	var header []formRow
	if !early {
		header = append(header, fact("Last scan · "+scan.At.Local().Format("2 Jan 15:04"), scan.Category.Label()+" · "+amountText(scan.Budget.Value, scan.Budget.Unit)))
		source := scan.League
		if scan.Partial {
			source += " · Partial scan"
		}
		header = append(header, hint(source))
		switch {
		case busy:
			header = append(header, hint("Showing the previous scan until the new one finishes."))
		case err != nil || current != scan.Budget || q.category != scan.Category:
			header = append(header, hint("Budget or category changed. Scan again to apply the new settings."))
		case !interactive:
			header = append(header, hint("Saved estimates · Scan again for current prices and buying options."))
		}
		if live && r.Coverage.Problem != "" {
			left = append(left, warning(r.Coverage.Problem))
		}
	}
	if scan.ForgeNote != "" {
		header = append(header, hint(scan.ForgeNote))
	}
	options := scan.Deals
	if len(options) == 0 {
		if early {
			return left, []formRow{heading("Comparing prices…"), hint("Waiting for a profitable match within your budget.")}
		}
		right := append(header, heading("No clear profit found"), hint("No option with enough price evidence cleared the costs within this budget."))
		if r.Markets.Problem != "" {
			right = append(right, warning(r.Markets.Problem))
		}
		return left, right
	}
	label := "Best estimated profit"
	if early {
		label = "Early estimate · still checking"
		q.index = 0
	} else {
		rows, chosen := vm.profitRanking(options, money)
		left, options = append(left, rows...), chosen
	}
	if q.index > 0 {
		label = fmt.Sprintf("Est. profit · #%d of %d", q.index+1, len(options))
	}
	o := options[q.index]
	var right []formRow
	gain := label + " · " + money.gain(o.Gain)
	if lead := o.Market; lead != nil {
		if lead.Forge != nil && lead.Forge.Evidence != nil && q.index == 0 {
			gain = "Estimated profit if sold · " + money.gain(o.Gain)
		}
		right = vm.marketPlan(*lead, r, money, interactive && len(o.Buy) == 0, callout(gain+" · "+profitROI(lead.ROI)))
		if len(o.Buy) > 0 {
			var actions []formRow
			if len(o.Buy) == 1 {
				if f := lead.Forge; f != nil && f.Evidence != nil {
					e := f.Evidence
					levels := count(e.LowLevel)
					if e.HighLevel != e.LowLevel {
						levels += "–" + count(e.HighLevel)
					}
					actions = append(actions,
						hint(fmt.Sprintf("Item level %d · Equip at level %d after forging", o.Buy[0].Item.ItemLevel, e.EquipLevel)),
						hint(e.Rolls),
						hint(fmt.Sprintf("%d sellers · Item level %s · Similar rolls, same quality and sockets", e.Sellers, levels)),
						fact("Lowest ask · "+f.Upgrade, money.amount(e.LowestAsk)))
				} else if info := listingDetails(o.Buy[0].listing()); info != "" {
					actions = append(actions, hint(info))
				}
			}
			if interactive {
				for _, l := range o.live.Buy {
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
			}
			right = slices.Insert(right, 2, actions...)
		}
		switch {
		case lead.Forge != nil && lead.Forge.Evidence != nil:
			right = append(right, hint("Preview the rolls at the Verisium Anvil. Gold costs extra."))
		case lead.CheckedAsks:
			right = append(right, hint("Checked against at least three sellers per item. Allow for gold and access costs."))
		case lead.Forge != nil || lead.Rings != nil:
			right = append(right, hint("Index estimate. Check availability and rolls. Gold and access cost extra."))
		default:
			right = append(right, fact("Estimated proceeds", money.amount(lead.Proceeds)), hint("Based on six hours of trades, with 10% off resale. Orders may never fill. Gold costs extra."))
		}
	} else {
		right = append([]formRow{callout(gain)}, vm.quickListing(o, money, interactive)...)
	}
	return left, append(header, right...)
}

func (vm *viewModel) quickListing(o quickDeal, money profitMoney, interactive bool) []formRow {
	s := &vm.desk.finder
	c := o.Listing
	l, q := c.Ask.listing(), c.Quote
	ask := money.amount(l.Divine)
	if l.Amount > 0 && price.Unit(l.Currency) != money.unit && slices.Contains(unitOrder, price.Unit(l.Currency)) {
		ask = amountText(l.Amount, price.Unit(l.Currency)) + " · " + ask
	}
	caption := (profit.Choice{Steps: c.Steps}).Action()
	if len(c.Steps) > 0 && c.Conditional {
		caption = "Start with " + caption
	}
	out := []formRow{summaryTile(l.Item, caption)}
	label := "Buy"
	if l.Stack > 1 {
		label = "Buy all " + count(l.Stack)
	}
	out = append(out, fact(label, ask))
	if len(o.Buy) > 0 {
		if info := listingDetails(l); info != "" {
			out = append(out, hint(info))
		}
	}
	if interactive && len(o.Buy) > 0 {
		buy := vm.buyButton(s.report, o.live.Buy[0], originalAsk(l, money))
		out = append(out, primary(buy.label, buy.action), travelHint(), buttons(button("Inspect", func() { vm.inspectProfitChoice(o.live.Listing) })))
	}
	out = money.appendSteps(out, c.Steps)
	if c.Conditional {
		out = append(out, hint("Recheck after the first steps. Further materials depend on the roll."), fact("Average spend", money.amount(q.Investment)))
	}
	out = append(out, fact("Maximum spend", money.amount(l.Divine+q.MaxCost)), fact("Estimated resale", money.amount(q.Low)))
	if c.Random {
		out = append(out, warning(fmt.Sprintf("Random craft · %s chance of a loss. Estimates average the possible outcomes. Inspect the steps before crafting.", targetChance(q.Loss))))
	}
	out = append(out, hint(fmt.Sprintf("Based on %d or more close sellers. Check the listing and competing rolls.", q.Sellers)))
	if interactive && len(o.Buy) == 0 {
		out = append(out, buttons(button("Inspect", func() { vm.inspectProfitChoice(o.live.Listing) }), button("Trade site ↗", func() { vm.openOfferSearch(*o.live.Listing, false) })))
	}
	return out
}

func (vm *viewModel) inspectProfitChoice(c *profit.Choice) {
	s := &vm.desk.finder
	s.selected = c
	s.normalized, s.research, s.compareRoutes = false, false, false
	vm.redraw()
}
