package main

import (
	"context"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// Synthetic sellers and stable amounts for the original / stricter journey.
func brambleExample(o *ui.Options) scenario {
	it := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Name: "Bramble Cloak", BaseType: "Assassin Garb", ItemLevel: 80, Quality: 20}
	mine := &price.ItemSummary{BaseType: it.BaseType, Props: []price.ItemProp{{Name: "Evasion Rating", Value: 1439}, {Name: "Energy Shield", Value: 451}}}
	a := price.Listing{Amount: 8, Divine: 8, Currency: "divine", Seller: "example-a", Gap: "−22 energy shield", Status: price.ListingUsed, Standing: price.StandingSame, Cmp: &price.Comparison{}, Item: mine}
	b := price.Listing{Amount: 22, Divine: 22, Currency: "divine", Seller: "example-b", Gap: "+41 evasion", Status: price.ListingUsed, Standing: price.StandingSame, Cmp: &price.Comparison{}, Item: mine}
	r := &price.Result{Item: it, Mine: mine, League: "Offline example", Basis: price.BasisSimilar, Headline: price.Amount{Value: 10, Unit: price.UnitDivine}, Confidence: price.ConfidenceLow, ConfidenceReason: "Few close listings", Listings: 2, Like: 2, Compared: []price.Listing{a, b}, Filters: []price.FilterRow{{ID: "Energy Shield", Label: "Energy Shield · 451"}}}
	o.Reprice = func(context.Context, []price.FilterChoice) *price.Result {
		strict := *r
		strict.Headline.Value = 11
		strict.Listings, strict.Like = 1, 1
		strict.Compared = []price.Listing{b}
		return &strict
	}
	return scenario{item: it, result: r}
}
