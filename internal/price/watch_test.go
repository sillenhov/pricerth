package price

import (
	"context"
	"testing"

	"pricerth/internal/trade"
)

func TestWatchOfferUsesOnlyHardFiltersAndIndependentListings(t *testing.T) {
	it, m := ladderHelmet(t, "fire:2", "rar:1")
	ls := newLadderSetup(t, nil)
	ls.opts.Filters = []FilterChoice{{ID: ladderMods["fire"].id, Required: true}, {ID: ladderMods["rar"].id, Weight: 2}}
	ls.api.answer = func(string) searchAnswer {
		return searchAnswer{prices: []trade.Price{div(4), div(4), div(4)}, items: []map[string]any{likeMine(), likeMine(), likeMine()}, ids: []string{"a", "b", "c"}}
	}
	res, _, _ := ls.run(t, context.Background(), it, m)
	rule := res.OfferRule()
	if rule == nil || len(rule.Required) != 1 || rule.Lowest(res) != 4 {
		t.Fatalf("watch %+v mine %+v, entries %v", rule, res.Mine, len(res.Compared))
	}
	good := res.Compared[0]
	bad := *good.Item
	bad.Mods = nil
	res.OwnListing = &Listing{ID: "mine", Seller: "same"}
	res.Compared = []Listing{{ID: "mine", Item: good.Item, Divine: 0.1}, {Seller: "SAME", Item: good.Item, Divine: 0.2}, {Status: ListingBait, Item: good.Item, Divine: 0.3}, {fresh: true, Item: good.Item, Divine: 0.4}, {Item: &bad, Divine: 1}}
	if rule.Lowest(res) != 0 {
		t.Fatal("included excluded offer")
	}
	rule.Required = []Minimum{{ID: "Energy Shield", Property: true, Value: 451}}
	bad.Props = []ItemProp{{"Energy Shield", 450}}
	if rule.Matches(it.Class, &bad) {
		t.Fatal("below required property")
	}
	bad.Props[0].Value++
	if !rule.Matches(it.Class, &bad) {
		t.Fatal("exact minimum")
	}
	bad.Corrupted = true
	if rule.Matches(it.Class, &bad) {
		t.Fatal("changed corruption state")
	}
}
