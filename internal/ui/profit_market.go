package ui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/profit"
)

// Exchange averages and recipe indexes do not represent purchasable
// listings. Keep them out of the Inspect, crafting and watch actions.
func (vm *viewModel) marketRows(r *profit.Report, interactive bool) []formRow {
	s := &vm.desk.finder
	leads := slices.Clone(r.Markets.Leads)
	roi := s.order == "ROI"
	slices.SortStableFunc(leads, func(a, b profit.MarketLead) int {
		if roi && a.ROI != b.ROI {
			return cmp.Compare(b.ROI, a.ROI)
		}
		return cmp.Compare(b.Profit, a.Profit)
	})
	out := []formRow{heading("Market leads · " + count(len(leads)))}
	money := s.money()
	if interactive {
		out = append(out, buttons(
			button("‹ Listings · "+count(len(r.Results)), func() { s.showMarket = false; vm.redraw() }),
			formButton{"Profit", func() { s.order = "Profit"; vm.redraw() }, !roi},
			formButton{"ROI", func() { s.order = "ROI"; vm.redraw() }, roi},
		))
		if r.Partial {
			out = append(out, hint("Listing scan paused. Open Listings to resume."))
		}
	} else {
		money = reportMoney(r, s.filters.Units.Unit(""))
		out = append(out, hint("The listing scan is still running."))
	}
	if slices.ContainsFunc(leads, func(l profit.MarketLead) bool { return l.Rings == nil }) {
		end := r.Markets.End.Local()
		out = append(out, hint(fmt.Sprintf("%s · Exchange %s–%s · completed trades", r.League, end.Add(-6*time.Hour).Format("15:04"), end.Format("15:04"))),
			hint("Whole-lot prices. Check every order in game. Orders may never fill."))
	}
	drop := "Gains allow for a 10% drop."
	if slices.ContainsFunc(leads, func(l profit.MarketLead) bool { return l.Forge != nil }) {
		drop = "Resale discount · 50% for Runeforging, 10% elsewhere."
	}
	out = append(out, hint(drop+" Gold and map access cost extra."))
	for _, lead := range leads {
		gain := fact("Potential gain", money.gain(lead.Profit)+" · "+profitROI(lead.ROI))
		out = append(out, vm.marketPlan(lead, r, money, interactive, gain)...)
	}
	return out
}

func (vm *viewModel) marketPlan(lead profit.MarketLead, r *profit.Report, money profitMoney, interactive bool, gain formRow) []formRow {
	var out []formRow
	switch {
	case lead.Forge != nil:
		p := lead.Forge
		// Material orders are placed in whole exalts. Show the budget
		// currency alongside the totals, never as fractional orders.
		ex := reportMoney(r, price.UnitExalted)
		total := func(v float64) string {
			if ex.unit == money.unit {
				return money.amount(v)
			}
			return ex.amount(v) + " · " + money.amount(v)
		}
		out = append(out, heading(p.Name+" · Runeforging"), gain,
			fact("Buy "+p.Base, ex.amount(p.Start)),
			fact(fmt.Sprintf("%d Verisium", p.Verisium), ex.amount(p.Ore)),
			fact("1 Medved's Crest of the Circle", ex.amount(p.Crest)),
			fact("Total cost", total(lead.Cost)),
			fact("Est. resale · "+p.Upgrade, total(lead.Proceeds)))
		if e := p.Evidence; e != nil {
			out = append(out, hint("Resale assumes 50% of "+ex.amount(e.ResaleLimit)+" from competing asks and poe.ninja, rounded down. A sale is uncertain."))
		} else {
			out = append(out, hint("Recipe estimate only. Individual rolls and item levels have not been matched."),
				hint("Preview at the Verisium Anvil. Check rolls and sockets."))
		}
		if interactive {
			out = append(out, buttons(
				button("Check base ↗", func() { vm.browseProfit(p.URL(false, r.League)) }),
				button("Check upgrade ↗", func() { vm.browseProfit(p.URL(true, r.League)) })))
		}
	case lead.Rings != nil:
		rings := lead.Rings
		out = append(out, heading(lead.Sell+" · ring recipe"), gain, hint(rings.Source+" · verify each price"),
			hint("First find the hidden room in Azmerian Ranges. Exchange one of each ring at the altar. Rolls vary."))
		var links []formButton
		for i, v := range rings.Prices {
			label := "Buy " + rings.Item(i).Name
			if i == 3 {
				label = "Sell " + lead.Sell
			}
			out = append(out, fact(label, money.amount(v)))
			if interactive {
				links = append(links, button([]string{"Grip ↗", "Pass ↗", "Respite ↗", "Taming ↗"}[i], func() {
					vm.browseProfit(rings.URL(i, r.League))
				}))
			}
		}
		out = append(out, fact("Total to buy", money.amount(lead.Cost)))
		if interactive {
			out = append(out, buttons(links...))
		}
	case lead.ReceiveExalted > 0:
		out = append(out, heading(lead.Sell+" · 3 exchange orders"), gain,
			fact(fmt.Sprintf("1. Buy %d × %s", lead.Inputs, lead.Buy), fmt.Sprintf("At most %d ex total", lead.PayExalted)),
			fact(fmt.Sprintf("2. Trade all %d for", lead.Inputs), fmt.Sprintf("%d × %s", lead.Outputs, lead.Sell)),
			fact(fmt.Sprintf("3. Sell all %d", lead.Outputs), fmt.Sprintf("At least %d ex total", lead.ReceiveExalted)),
			hint(fmt.Sprintf("Check order 2 first · %d Greater Jeweller's Orbs traded on this pair. Allow for three gold fees.", lead.MiddleVolume)))
	default:
		name := lead.Buy
		if lead.Buy != lead.Sell {
			name += " · reforge"
		}
		out = append(out, heading(name), gain, fact(fmt.Sprintf("Buy %d", lead.Inputs), fmt.Sprintf("At most %d ex total", lead.PayExalted)))
		sell := fmt.Sprintf("Resell %d unchanged", lead.Outputs)
		if lead.Buy != lead.Sell {
			out = append(out, hint(fmt.Sprintf("Reforging Bench · combine 3 at a time, %d times.", lead.Outputs)))
			sell = fmt.Sprintf("Sell %d × %s", lead.Outputs, lead.Sell)
		}
		out = append(out, fact(sell, fmt.Sprintf("At least %d chaos total", lead.ReceiveChaos)),
			hint(fmt.Sprintf("Units traded · %d for exalts · %d for chaos", lead.InputVolume, lead.OutputVolume)))
	}
	return out
}
