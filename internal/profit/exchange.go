package profit

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// Only a specific stackable has a buy direction. Broad categories keep
// their normal listing search. An index price cannot stand in for stock.
func (m liveMarket) exchangeID(c Criteria) string {
	if c.Base == "" || c.Name != "" || m.deps.Game == nil || !strings.HasPrefix(gamedata.ClassCategory(c.Class), "currency") {
		return ""
	}
	id, _ := m.deps.Game.ExchangeID(c.Base)
	return id
}

func (m liveMarket) exchange(ctx context.Context, league string, rates price.Rates, f Filters, p Probe, want string) (Snapshot, Coverage) {
	have := trade.CurrencyExalted
	if want == trade.CurrencyExalted {
		have = trade.CurrencyDivine
	}
	c := Coverage{Scope: "Exchange · " + p.Criteria.Base}
	unit, ok := rates.ToDivine(price.Amount{Value: 1, Unit: price.Unit(have)})
	if !ok || !valid(unit) {
		c.Problem = "No current exchange rate. Cannot compare the asking prices in divine orbs."
		return nil, c
	}
	r, err := m.client.Exchange(ctx, league, trade.NewExchangeRequest(have, want))
	if err != nil {
		c.Problem = probeError(err)
		return nil, c
	}
	c.Total, c.Returned = r.Total, len(r.Result)
	var link string
	if r.ID != "" {
		link = trade.ExchangeURL(league, r.ID)
	}
	var offers Snapshot
	now := time.Now()
	for key, v := range r.Result {
		if v == nil || v.Listing.Account.Name == "" {
			c.Rejected++
			continue
		}
		indexed, _ := time.Parse(time.RFC3339, v.Listing.Indexed)
		start := len(offers)
		for i, ratio := range v.Listing.Offers {
			pay, get := ratio.Exchange, ratio.Item
			if pay.Currency != have || get.Currency != want || !valid(pay.Amount) || !valid(get.Amount) ||
				get.Amount != math.Trunc(get.Amount) || pay.Amount != math.Trunc(pay.Amount) || float64(get.Stock) < get.Amount {
				continue
			}
			// Quote the smallest whole trade. Extra stock is neither a
			// promised buyer nor an excuse to scale up the profit.
			l := price.Listing{
				ID: fmt.Sprintf("exchange/%s/%s/%d", want, key, i), Seller: v.Listing.Account.Name, Indexed: indexed,
				Amount: pay.Amount / get.Amount, Currency: have, Divine: unit * pay.Amount / get.Amount,
				Stack: int(get.Amount), Stock: get.Stock,
				Item: &price.ItemSummary{Class: p.Criteria.Class, BaseType: p.Criteria.Base, Rarity: "Currency"},
			}
			evidenceOnly := p.Finished
			if low, high, ok := p.band(f); ok {
				amount := lotPrice(l)
				evidenceOnly = evidenceOnly || amount < low || amount > high
			}
			offers = append(offers, Offer{Listing: l, Origin: "Exchange", MarketURL: link, Seen: now, EvidenceOnly: evidenceOnly})
		}
		if len(offers) == start {
			c.Rejected++
		} else {
			c.Fetched++
		}
	}
	return offers, c
}
