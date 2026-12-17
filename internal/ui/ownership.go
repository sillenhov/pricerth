package ui

import (
	"fmt"
	"time"

	"pricerth/internal/project"
)

const eventDate = "2 Jan 2006 · 15:04"

func purchaseRows(acquired time.Time, x *project.Investment, paid float64, known bool) []formRow {
	if x != nil {
		return investmentRows(x)
	}
	amount := "Unknown"
	if known {
		amount = sessionAmount(paid)
	}
	r := []formRow{fact("Purchase cost", amount)}
	if !acquired.IsZero() {
		r = append(r, hint("Tracked since "+acquired.Local().Format(eventDate)))
	}
	return r
}

func (vm *viewModel) holdingTimeline(h project.Holding, now time.Time) []formRow {
	out := []formRow{heading("Ownership · " + h.Name)}
	out = append(out, purchaseRows(h.Acquired, h.Investment, h.Paid*float64(h.Quantity), h.PaidKnown)...)
	if x := h.Investment; x != nil {
		for _, s := range vm.sessions.list {
			if s.ID != x.Session || s.Status != project.Active || s.Next == "" {
				continue
			}
			amount := "Unknown"
			if s.NextKnown {
				reserve := s.NextCost
				if s.Recipe != nil {
					reserve = max(reserve, s.Recipe.Reserve)
				}
				amount = sessionAmount(reserve)
			}
			out = append(out, fact("Planned reserve · unspent", amount))
		}
	}
	if h.Quoted.IsZero() || h.Unit <= 0 {
		out = append(out, hint("No recorded valuation."))
	} else {
		label := "Last value per unit"
		if now.Sub(h.Quoted) > 24*time.Hour {
			label = "Stale value per unit"
		}
		out = append(out, fact(label, sessionAmount(h.Unit)), hint(h.Quoted.Local().Format(eventDate)))
	}
	if h.Item != nil && vm.desk.items.open != nil && h.Listing != nil {
		out = append(out, primary("Recheck saved item", func() {
			vm.desk.items.open(project.WorkItem{ID: h.Key(), League: h.League, Item: h.Item, Page: "Valuation", Asks: [2]float64{h.Listing.Changes[0].Unit, h.Listing.Latest()}})
		}))
	}
	if !h.PaidKnown {
		out = append(out, hint("Estimated net unknown · missing cost"))
	}
	return append(out, askHistory(h, now)...)
}

func saleTimeline(s project.Sale) []formRow {
	r := purchaseRows(s.Acquired, s.Investment, s.Spent, s.SpentKnown)
	if s.Estimated > 0 {
		r = append(r, fact("Estimate at check", sessionAmount(s.Estimated)))
	}
	if s.Listing != nil {
		for _, a := range s.Listing.Changes {
			r = append(r, fact("Ask · "+a.At.Local().Format(eventDate), sessionAmount(a.Unit)))
		}
		r = append(r, fact("Time to sell", fmt.Sprintf("%.1f h", s.Hours)))
	}
	return append(r, fact("Sold · "+s.At.Local().Format(eventDate), sessionAmount(s.Received)))
}
