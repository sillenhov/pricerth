package ui

import (
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func div(v float64) price.Amount   { return price.Amount{Value: v, Unit: price.UnitDivine} }
func ex(v float64) price.Amount    { return price.Amount{Value: v, Unit: price.UnitExalted} }
func chaos(v float64) price.Amount { return price.Amount{Value: v, Unit: price.UnitChaos} }

// testRates: 1 divine = 195.8 exalted = 30.8 chaos (spec §7.4).
var testRates = price.Rates{ExaltedPerDivine: 195.8, ChaosPerDivine: 30.8, Source: "poe.ninja"}

var testNow = time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

func rareRing() *parser.Item {
	return &parser.Item{Class: "Rings", Rarity: parser.RarityRare, Name: "Skull Whorl", BaseType: "Topaz Ring", ItemLevel: 75}
}

// cl is a compared listing priced in divines.
func cl(d float64, st price.Standing) price.Listing {
	return price.Listing{Amount: d, Currency: "divine", CurrencyName: "Divine Orb", Divine: d, Status: price.ListingUsed,
		Standing: st, Indexed: testNow.Add(-time.Hour)}
}

// final applies res to a fresh view model for the rare ring and returns it.
func final(res *price.Result) *viewModel {
	vm := newViewModel(rareRing(), "Conquerors of Wraeclast")
	if res.Rates == (price.Rates{}) {
		res.Rates = testRates
	}
	vm.applyFinal(res)
	return vm
}

// similarResult is the spec's example: 7.0 divine from 12 listings like yours.
func similarResult() *price.Result {
	compared := []price.Listing{cl(7, price.StandingBetter), cl(8, price.StandingSame), cl(10, price.StandingBetter)}
	for _, d := range []float64{0.65, 4, 4.5, 5, 5.5, 6, 6.5, 9, 25} {
		compared = append(compared, cl(d, price.StandingWorse))
	}
	return &price.Result{
		Headline: div(7), Low: div(0.65), High: div(25), Confidence: price.ConfidenceMedium,
		ConfidenceReason: "few listings as good as yours",
		Listings:         10, Like: 12, HeadlineSource: price.SourceTrade, Basis: price.BasisSimilar,
		TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc",
		Compared: sortByDivine(compared),
	}
}

func sortByDivine(l []price.Listing) []price.Listing {
	out := append([]price.Listing(nil), l...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].Divine < out[j-1].Divine; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
