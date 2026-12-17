package ui

import (
	"reflect"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// exAsk is a compared listing asking n exalted.
func exAsk(n float64, st price.Standing) price.Listing {
	l := cl(n/testRates.ExaltedPerDivine, st)
	l.Amount, l.Currency, l.CurrencyName = n, "exalted", "Exalted Orb"
	return l
}

// floorResult is the live pass's body armour: a trade price under one
// exalted, the listings as good or better asking 1 exalted each.
func floorResult(headline price.Amount) *price.Result {
	var compared []price.Listing
	for i := 0; i < 11; i++ {
		compared = append(compared, exAsk(1, price.StandingBetter))
	}
	compared = append(compared, exAsk(0.4, price.StandingWorse))
	return &price.Result{
		Headline: headline, Low: ex(0.4), High: ex(1), Confidence: price.ConfidenceHigh,
		ConfidenceReason: "many listings like yours",
		Listings:         12, Like: 11, HeadlineSource: price.SourceTrade, Basis: price.BasisSimilar,
		TradeURL: "https://www.pathofexile.com/trade2/search/poe2/X/abc",
		Compared: sortByDivine(compared),
	}
}

// A1: an item that is not currency, priced by the trade search under 0.995
// exalted, reads "under 1 exalted" and "Not worth listing."; the meaning
// line follows as an ordinary line, the rest as today.
func TestFloor(t *testing.T) {
	a := final(floorResult(ex(0.63))).answer()
	if a.Kind != answerPrice || a.Qualifier != "under" || a.Numeral != "1" || a.UnitWord != "exalted" {
		t.Errorf("headline %q %q %q, want under 1 exalted", a.Qualifier, a.Numeral, a.UnitWord)
	}
	if a.Meaning != "Not worth listing." || a.MeaningNext != "" || a.Trust.Reason != "11 close matches" {
		t.Errorf("meaning %q, next %q", a.Meaning, a.MeaningNext)
	}
	if a.Others != nil {
		t.Errorf("the other units are left out: %+v", a.Others)
	}
	plain := final(floorResult(ex(1.3))).answer()
	if !reflect.DeepEqual(a.Asks, plain.Asks) || len(a.Asks.Rows) == 0 || a.Asks.Rows[0].Prices != "1 ex" {
		t.Errorf("asking prices %+v, want %+v", a.Asks, plain.Asks)
	}
	if !reflect.DeepEqual(a.Trust, plain.Trust) || !a.Trust.Show || !reflect.DeepEqual(a.Cautions, plain.Cautions) {
		t.Errorf("trust %+v cautions %q", a.Trust, a.Cautions)
	}

	// A headline in divines is weighed in exalted: 0.003 div = 0.59 ex.
	if a := final(floorResult(div(0.003))).answer(); a.Numeral != "1" || a.Qualifier != "under" || a.UnitWord != "exalted" {
		t.Errorf("divine headline: %q %q %q", a.Qualifier, a.Numeral, a.UnitWord)
	}
}

func TestFloorNotApplied(t *testing.T) {
	type want struct{ qualifier, numeral, unit, meaning string }
	similar := ""
	tests := []struct {
		name string
		vm   func() *viewModel
		want want
	}{
		{"0.999 ex rounds to 1", func() *viewModel { return final(floorResult(ex(0.999))) },
			want{"about", "1", "exalted", similar}},
		{"1.3 ex", func() *viewModel { return final(floorResult(ex(1.3))) },
			want{"about", "1.3", "exalted", similar}},
		{"currency at 0.945 ex", func() *viewModel {
			vm := newViewModel(&parser.Item{Class: "Stackable Currency", Rarity: parser.RarityCurrency, BaseType: "Orb of Augmentation"}, "")
			res := floorResult(ex(0.945))
			res.Rates = testRates
			vm.applyFinal(res)
			return vm
		}, want{"about", "0.94", "exalted", similar}}, // 0.945 is 0.94499… in binary
		{"no rates", func() *viewModel {
			vm := newViewModel(rareRing(), "")
			vm.applyFinal(floorResult(ex(0.63)))
			return vm
		}, want{"about", "0.63", "exalted", similar}},
		{"a market price, not the trade search", func() *viewModel {
			vm := newViewModel(&parser.Item{Rarity: parser.RarityUnique, Name: "Bramblejack", BaseType: "Wooden Plate"}, "")
			vm.applyFinal(&price.Result{Headline: ex(0.63), HeadlineSource: price.SourceNinja, Basis: price.BasisMarket, Rates: testRates})
			return vm
		}, want{"", "0.63", "exalted", "poe.ninja price."}},
	}
	for _, tt := range tests {
		a := tt.vm().answer()
		got := want{a.Qualifier, a.Numeral, a.UnitWord, a.Meaning}
		if got != tt.want || a.MeaningNext != "" {
			t.Errorf("%s: %+v next %q, want %+v", tt.name, got, a.MeaningNext, tt.want)
		}
	}
}

// E, C and D still switch the comparison rows; the headline stays
// "under 1 exalted" without the other units. D shows chaos: 0.63 ex is
// under 0.01 divine (spec §5, the rows follow).
func TestFloorWithUnitSelected(t *testing.T) {
	for u, rows := range map[price.Unit]price.Unit{price.UnitChaos: price.UnitChaos, price.UnitDivine: price.UnitChaos,
		price.UnitExalted: price.UnitExalted} {
		vm := final(floorResult(ex(0.63)))
		vm.setUnit(price.UnitChaos)
		vm.setUnit(u)
		a := vm.answer()
		if a.Qualifier != "under" || a.Numeral != "1" || a.UnitWord != "exalted" || a.Others != nil {
			t.Errorf("%s: headline %q %q %q others %+v", u, a.Qualifier, a.Numeral, a.UnitWord, a.Others)
		}
		if vm.Unit != rows || a.Asks.Rows[0].Prices != vm.listingLines(testNow)[1].Row.Price+" "+shortUnit(rows) {
			t.Errorf("%s: rows in %s, table %+v", u, vm.Unit, a.Asks)
		}
		if a.Meaning != "Not worth listing." {
			t.Errorf("%s: meaning %q", u, a.Meaning)
		}
	}
}

// A provisional estimate keeps the threshold and withholds listing advice.
func TestFloorPartial(t *testing.T) {
	vm := newViewModel(rareRing(), "")
	vm.Rates = testRates
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(0.63),
		Listings: 10, Confidence: price.ConfidenceMedium}})
	a := vm.answer()
	if a.Qualifier != "under" || a.Numeral != "1" || a.Meaning != textReviewFloor ||
		a.MeaningNext != "Cheapest asking prices of 10 listings." {
		t.Errorf("partial: %+v", a)
	}
}

func TestFloorWithUncertainOffers(t *testing.T) {
	for name, modify := range map[string]func(*price.Result){
		"wide spread": func(r *price.Result) {
			r.Confidence = price.ConfidenceLow
			r.ConfidenceReason = "Conflicting asks for the defining stats"
			r.Cautions = []string{"Wide spread among close sellers."}
		},
		"few sellers":   func(r *price.Result) { r.Confidence = price.ConfidenceLow },
		"missing stats": func(r *price.Result) { r.Cautions = []string{"Missing stats."} },
		"revised":       func(r *price.Result) { r.Revision = &price.MarketRevision{Sellers: 5} },
		"filters":       func(r *price.Result) { r.FilterError = "Search failed." },
	} {
		t.Run(name, func(t *testing.T) {
			r := floorResult(ex(.773))
			modify(r)
			vm := final(r)
			for _, quick := range []bool{false, true} {
				vm.desk.prefs.Quick = quick
				a := vm.answer()
				if a.Qualifier != "under" || a.Numeral != "1" || a.Meaning != textReviewFloor || len(a.Cautions) != len(r.Cautions) {
					t.Fatalf("quick %v: %+v", quick, a)
				}
			}
		})
	}
}

// m2: the floor is decided by the headline as it would be printed: under 1 exalted as printed
// ("0.99") is under the floor.
func TestFloorBoundary(t *testing.T) {
	for v, want := range map[float64]string{0.9949: "under 1 exalted", 0.995: "under 1 exalted",
		0.9951: "about 1 exalted", 1.0: "about 1 exalted",
		0.004: "under 1 exalted"} { // prints "250 per exalted"
		a := final(floorResult(ex(v))).answer()
		if got := a.Qualifier + " " + a.Numeral + " " + a.UnitWord; got != want {
			t.Errorf("%v ex: %q, want %q", v, got, want)
		}
	}
}

// m4: an item better than every listing found ("above") is not "not worth listing": it reads as
// any "above" answer.
func TestFloorNotAbove(t *testing.T) {
	res := floorResult(ex(0.63))
	res.Basis = price.BasisAbove
	a := final(res).answer()
	if a.Qualifier != "over" || a.Numeral != "0.63" || a.UnitWord != "exalted" ||
		a.Meaning != "The closest items are weaker than yours." || a.MeaningNext != "" || a.Others == nil {
		t.Errorf("above: %q %q %q, meaning %q next %q others %+v", a.Qualifier, a.Numeral, a.UnitWord, a.Meaning, a.MeaningNext, a.Others)
	}
}
