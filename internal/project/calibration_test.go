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

func TestCalibrationWalkForward(t *testing.T) {
	r := &price.Result{Item: &parser.Item{Class: "Body Armours"}, Mine: &price.ItemSummary{Rarity: "Rare", BaseType: "Garb"}, Suggestions: &price.ListingPrices{Quick: 7, Fair: 10, Patient: 12}, Basis: price.BasisSimilar}
	now := time.Now()
	var lib Library
	for i := range 8 {
		lib.Sales = append(lib.Sales, Sale{At: now.Add(-time.Duration(i) * time.Hour), League: "New", Class: r.Item.Class, Base: "Garb", Rarity: "Rare", Received: 12, Estimated: 10, Quick: 7, Patient: 10.5})
	}
	a := lib.PersonalAsk("New", r, now)
	if a.Tested != 3 || a.Paused || a.MarketError <= a.AdjustedError || a.AdjustedError != .125 || a.Ask <= 10 {
		t.Fatal(a)
	}
	// The last three sales reverse the prior bias. Training on the whole
	// dataset or iterating newest first would miss the error.
	for i := range 3 {
		lib.Sales[i].Received = 10
	}
	b := lib.PersonalAsk("New", r, now)
	if b.Tested != 3 || !b.Paused || b.Ask != 0 || b.MarketError != 0 || b.AdjustedError != .05 {
		t.Fatal(b)
	}
	r.BoundKind = price.BoundKind("floor")
	if lib.PersonalAsk("New", r, now).Count != 0 {
		t.Fatal("bound used as estimate")
	}
}

func TestSaleTimingIgnoresUnknownAsksAndOtherPrices(t *testing.T) {
	var xs []Sale
	for _, n := range []float64{1, 2, 3, 4, 50, 0} {
		xs = append(xs, Sale{Asking: 9, Estimated: 10, Hours: n})
	}
	xs = append(xs, Sale{Hours: 1000, Estimated: 10, Asking: 50}, Sale{Hours: 300, Estimated: 10})
	w := saleWindow(xs, 1)
	if w.Count != 5 || w.Median != 3 || w.Low != 2 || w.High != 4 {
		t.Fatal(w)
	}
	if x := saleWindow(xs[1:], 1); x.Median != 0 || x.Count != 4 {
		t.Fatal(x)
	}
}
