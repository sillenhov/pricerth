package ui

import (
	"cmp"
	"fmt"
	"slices"
	"time"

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
			hint("Whole-lot prices. Check both orders in game. They may never fill."))
	}
	out = append(out, hint("Gains allow for a 10% drop. Gold and map access cost extra."))
	for _, lead := range leads {
		if rings := lead.Rings; rings != nil {
			out = append(out, heading(lead.Sell+" · ring recipe"), hint(rings.Source+" · verify each price"),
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
		} else {
			name := lead.Buy
			if lead.Buy != lead.Sell {
				name += " · reforge"
			}
			out = append(out, heading(name), fact(fmt.Sprintf("Buy %d", lead.Inputs), fmt.Sprintf("At most %d ex", lead.PayExalted)))
			sell := fmt.Sprintf("Resell %d unchanged", lead.Outputs)
			if lead.Buy != lead.Sell {
				out = append(out, hint(fmt.Sprintf("Reforging Bench · combine 3 at a time, %d times.", lead.Outputs)))
				sell = fmt.Sprintf("Sell %d × %s", lead.Outputs, lead.Sell)
			}
			out = append(out, fact(sell, fmt.Sprintf("At least %d chaos", lead.ReceiveChaos)),
				hint(fmt.Sprintf("Units traded · %d for exalts · %d for chaos", lead.InputVolume, lead.OutputVolume)))
		}
		out = append(out, fact("Potential gain", money.gain(lead.Profit)+" · "+profitROI(lead.ROI)))
	}
	return out
}
