package profit

import (
	"slices"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func preparationMaterial(name string) bool {
	return name == "Artificer's Orb" || name == "Armourer's Scrap" || name == "Blacksmith's Whetstone" || slices.Contains(craft.IronRunes(), name)
}

// A lead is a deterministic preparation with an observable asking-price
// gap. It never supplies a supported valuation, alert or roll probability.
// Even when the estimator rejects a wide spread, the player can inspect
// the cheapest competing finishes and the exact bill for getting there.
func (p *plan) considerLead(before price.Benchmark, steps []Step, child *position) {
	f, o := p.filters, p.offer
	b := child.ask
	if f.HighOnly || f.MinChance > 0 || len(steps) == 0 || len(b.Peers) < 3 || supported(before) && supported(b) || !reaches(child.item, f.Finish) {
		return
	}
	spend, ok := cost(steps)
	if !ok || !p.within(spend) {
		return
	}
	// Benchmark has already excluded self, duplicate and unreliable asks.
	// Keep the lowest close ask, including competitors otherwise discarded
	// by the valuation's outlier or confidence rules.
	floor := b.Peers[0].Divine
	for _, peer := range b.Peers {
		floor = min(floor, peer.Divine)
	}
	// Cap the spread at cheaper alternatives meeting the same search
	// and nearly the same displayed defences or damage. These competitors
	// can only lower the estimate, never establish support for it.
	goal := price.Totals(child.summary, false)
	for _, peer := range p.peers[price.StageOf(child.summary)] {
		if peer.Divine >= floor || peer.ID != "" && peer.ID == o.Listing.ID || strings.EqualFold(peer.Seller, o.Listing.Seller) || !price.SamePreparation(child.summary, peer.Item) {
			continue
		}
		totals := price.Totals(peer.Item, false)
		close := true
		for k, v := range f.Totals {
			if k != "Empty sockets" && totals[k] < v {
				close = false
			}
		}
		for _, k := range []string{"Energy Shield", "Evasion Rating", "Armour", price.PropPhysicalDPS, price.PropTotalDPS} {
			if totals[k] < goal[k]*.97 {
				close = false
			}
		}
		if close {
			floor = peer.Divine
		}
	}
	paid := o.Listing.Divine + spend
	margin := floor - paid
	if margin <= 0 || margin+1e-9 < f.MinProfit || margin/paid+1e-9 < f.MinROI || supported(before) && floor <= before.High+spend {
		return
	}
	reason := "Finished asks vary too much or have low confidence. Verify the resale price."
	if !supported(before) {
		reason = "The unchanged item has no reliable price range. Check whether crafting adds value."
	}
	q := Quote{Known: true, Cost: spend, MaxCost: spend, Investment: paid, Low: floor, Sellers: len(b.Peers), Conservative: margin, ROI: margin / paid}
	if p.lead == nil || better(q, p.lead.Quote) {
		p.lead = &Choice{Offer: o, Group: Lead, Reason: reason, Before: before, Steps: steps, Projected: child.item, Outcomes: []Outcome{{Probability: 1, Item: child.item, Market: b}}, Quote: q}
	}
}
