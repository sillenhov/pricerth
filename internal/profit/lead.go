package profit

import (
	"fmt"
	"slices"
	"strings"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func preparationMaterial(name string) bool {
	return name == "Artificer's Orb" || name == "Armourer's Scrap" || name == "Blacksmith's Whetstone" || slices.Contains(craft.IronRunes(), name)
}

// Physical weapons just below the desired DPS can be much cheaper.
// Include them when checking for competitors, never as a weaker goal.
const weaponFloor = .95

func sameWeaponStats(goal, t price.ItemTotals) bool {
	for _, k := range []string{"Attacks per Second", "Critical Hit Chance"} {
		if !valid(goal[k]) || t[k] != goal[k] {
			return false
		}
	}
	for _, k := range []string{price.PropPhysicalDPS, price.PropTotalDPS} {
		if !valid(goal[k]) || t[k] < goal[k]*.97 || t[k] > goal[k]*1.03 {
			return false
		}
	}
	return true
}

// Only use a third seller to corroborate a manual lead if all three
// weapons have nearly identical damage and the same attack speed and
// critical chance. The extra offer can only lower the asking price.
func weaponCheck(target *price.ItemSummary, goal, totals price.ItemTotals, peers []price.Listing, l price.Listing) bool {
	if len(peers) != 2 || l.Seller == "" || !valid(l.Divine) || l.Status == price.ListingNotCompared || l.UnreliableAsk() || !sameWeaponStats(goal, totals) {
		return false
	}
	for _, peer := range peers {
		if l.Divine > peer.Divine || strings.EqualFold(l.Seller, peer.Seller) || l.ID != "" && l.ID == peer.ID || !sameWeaponStats(goal, price.Totals(peer.Item, false)) {
			return false
		}
	}
	return !price.Compare(target, l.Item).Incomparable
}

// A lead is a deterministic preparation with an observable asking-price
// gap. It never supplies a supported valuation, alert or roll probability.
// Even when the estimator rejects a wide spread, the player can inspect
// the cheapest competing finishes and the exact bill for getting there.
func (p *plan) considerLead(before price.Benchmark, steps []Step, child *position) {
	f, o := p.filters, p.offer
	b := child.ask
	weapon := !f.Slams && f.Finish[price.PropPhysicalDPS] > 0
	check := weapon && len(b.Peers) == 2
	if f.HighOnly || f.MinChance > 0 || len(steps) == 0 || len(b.Peers) < 3 && !check || supported(before) && supported(b) || !reaches(child.item, f.Finish) {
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
	// Other competitors can only reduce the price used for a lead.
	goal := price.Totals(child.summary, false)
	var competingDPS float64
	for _, peer := range p.peers[price.StageOf(child.summary)] {
		if peer.ID != "" && peer.ID == o.Listing.ID || strings.EqualFold(peer.Seller, o.Listing.Seller) || !price.SamePreparation(child.summary, peer.Item) {
			continue
		}
		if peer.Divine >= floor && (!check || len(b.Peers) > 2) {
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
			ratio := .97
			if weapon && (k == price.PropPhysicalDPS || k == price.PropTotalDPS) {
				ratio = weaponFloor
			}
			if totals[k] < goal[k]*ratio {
				close = false
			}
		}
		if close && check && weaponCheck(child.summary, goal, totals, b.Peers, peer) {
			b.Peers = append(slices.Clone(b.Peers), peer)
			b.Reason = "Two full matches. The third seller matches damage, attack speed and critical chance only."
		}
		if close && peer.Divine < floor {
			floor = peer.Divine
			competingDPS = totals[price.PropPhysicalDPS]
		}
	}
	if len(b.Peers) < 3 {
		return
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
	if check {
		reason = b.Reason + " Check the rolls before buying."
	}
	if weapon && competingDPS > 0 {
		reason += fmt.Sprintf(" A %.0f physical DPS alternative sets the lower ask.", competingDPS)
	}
	q := Quote{Known: true, Cost: spend, MaxCost: spend, Investment: paid, Low: floor, Sellers: len(b.Peers), Conservative: margin, ROI: margin / paid}
	if p.lead == nil || better(q, p.lead.Quote) {
		p.lead = &Choice{Offer: o, Group: Lead, Reason: reason, Before: before, Steps: steps, Projected: child.item, Outcomes: []Outcome{{Probability: 1, Item: child.item, Market: b}}, Quote: q}
	}
}
