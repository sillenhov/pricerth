package profit

import (
	"math"
	"strings"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

// Only item searches use Instant Buyout. Imports and the bulk exchange
// can have prices and identities of their own, but no merchant button.
func (o Offer) InstantBuyout() bool {
	switch o.Origin {
	case "Trade", "Cache", "Price check":
		l := o.Listing
		return o.MarketURL == "" && l.ID != "" && !strings.HasPrefix(l.ID, "exchange/") &&
			l.Seller != "" && l.Item != nil && l.Item.BaseType != "" && !l.UnreliableAsk() &&
			valid(l.Amount) && l.Currency != "" && l.Stock == 0
	}
	return false
}

// BuyURL narrows the official page to this item's original asking currency
// and rolls. A search can still return lookalikes. Only the listing ID
// identifies a particular merchant offer.
func BuyURL(league string, l price.Listing) string {
	x := l.Item
	if league == "" || x == nil || x.BaseType == "" || !valid(l.Amount) || l.Currency == "" {
		return ""
	}
	c := Criteria{Class: x.Class, Base: x.BaseType, Rarity: x.Rarity}
	if x.Rarity == "Unique" {
		c.Name = x.Name
	}
	req := marketRequest(Filters{Criteria: c}, nil)
	q := &req.Query
	// Scored offers carry the full lot amount. Undo any division noise
	// from normalizing a stack to its unit price and back.
	ask := math.Round(l.Amount*1e8) / 1e8
	if !valid(ask) {
		return ""
	}
	q.SetFilter(trade.GroupTrade, "price", trade.Filter{Option: l.Currency, Min: &ask, Max: &ask})
	exact := func(group, id string, value int) {
		n := trade.F(float64(value))
		q.SetFilter(group, id, trade.RangeFilter(n, n))
	}
	if x.ItemLevel > 0 {
		exact(trade.GroupType, "ilvl", x.ItemLevel)
	}
	if l.Stack > 1 {
		exact(trade.GroupMisc, "stack_size", l.Stack)
	}
	if x.Quality > 0 || trade.ClassMaxSockets(x.Class) > 0 {
		exact(trade.GroupType, "quality", x.Quality)
	}
	if x.GemLevel > 0 {
		exact(trade.GroupMisc, "gem_level", x.GemLevel)
		if x.Sockets > 0 {
			exact(trade.GroupMisc, "gem_sockets", x.Sockets)
		}
	} else if trade.ClassMaxSockets(x.Class) > 0 {
		exact(trade.GroupEquipment, "total_augment_sockets", x.Sockets)
	}
	if x.WaystoneTier > 0 {
		exact(trade.GroupMap, "map_tier", x.WaystoneTier)
	}
	q.SetFilter(trade.GroupMisc, "corrupted", trade.BoolFilter(x.Corrupted || x.TwiceCorrupted))
	if x.Sanctified || x.Rarity == "Unique" {
		q.SetFilter(trade.GroupMisc, "sanctified", trade.BoolFilter(x.Sanctified))
	}
	// Avoid option, negative and hybrid-range stats with different
	// display/search semantics. Keep the link short enough for a browser.
	group := trade.StatGroup{Type: "and"}
	for _, m := range x.Mods {
		if !strings.HasPrefix(m.StatID, "explicit.stat_") || strings.Contains(m.StatID, "|") ||
			!valid(m.Value) || m.Value != math.Trunc(m.Value) || strings.Contains(m.Text, " to ") && strings.Contains(m.Text, "Damage") {
			continue
		}
		n := trade.F(m.Value)
		group.Filters = append(group.Filters, trade.StatFilter{ID: m.StatID, Value: &trade.StatValue{Min: n, Max: n}})
		if len(group.Filters) == 2 {
			break
		}
	}
	if len(group.Filters) > 0 {
		q.Stats = []trade.StatGroup{group}
	}
	return trade.SearchURLForQuery(league, req)
}
