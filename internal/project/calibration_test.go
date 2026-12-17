package project

import (
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func TestPersonalAskRequiresComparableRecentSales(t *testing.T) {
	r := &price.Result{Item: &parser.Item{Class: "Body Armours"}, Mine: &price.ItemSummary{Rarity: "Rare", BaseType: "Garb"}, Suggestions: &price.ListingPrices{Quick: 7, Fair: 10, Patient: 12}, Basis: price.BasisSimilar}
	var l Library
	now := time.Now()
	for i := range 6 {
		l.Sales = append(l.Sales, Sale{At: now.Add(-time.Duration(i) * time.Hour), League: "New", Class: r.Item.Class, Base: "Garb", Rarity: "Rare", Received: 12, Estimated: 10})
	}
	l.Sales[0].League = "Old"
	l.Sales[1].At = now.Add(-31 * 24 * time.Hour)
	if c := l.PersonalAsk("New", r, now); c.Ask != 0 || c.Count != 4 {
		t.Fatal(c)
	}
	l.Sales[0].League = "New"
	l.Sales[0].Received = 999
	if c := l.PersonalAsk("New", r, now); c.Ask != 11 || c.Count != 5 {
		t.Fatal(c)
	}
	for i := range l.Sales {
		l.Sales[i].Received = 20
	}
	if c := l.PersonalAsk("New", r, now); c.Ask != 11.5 {
		t.Fatal(c)
	}
	r.Suggestions.Patient = 10.1
	if c := l.PersonalAsk("New", r, now); c.Ask != 10.1 {
		t.Fatal(c)
	}
	r.Mine.Corrupted = true
	if c := l.PersonalAsk("New", r, now); c.Count != 0 {
		t.Fatal(c)
	}
}
