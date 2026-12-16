package ui

import (
	"reflect"
	"testing"

	"pricerth/internal/price"
)

// exl is a listing quoted in exalted, worth v exalted.
func exl(v float64, st price.Standing) price.Listing {
	l := cl(v/testRates.ExaltedPerDivine, st)
	l.Amount, l.Currency, l.CurrencyName = v, "exalted", "Exalted Orb"
	return l
}

// Spec §5: a whole quoted price below 100,000 prints in full only in the
// currency it was quoted in; converted to another, it is an estimate of it
// (three significant digits, never in full). 10 div is 1,958 ex at the test
// rates; 1,375 ex is quoted in exalted.
func TestConvertedPricesAreEstimates(t *testing.T) {
	compared := []price.Listing{exl(1375, price.StandingBetter), cl(10, price.StandingBetter), cl(12, price.StandingSame)}
	for _, d := range []float64{4, 5, 6} {
		compared = append(compared, cl(d, price.StandingWorse))
	}
	res := &price.Result{Headline: div(9), Basis: price.BasisSimilar, HeadlineSource: price.SourceTrade,
		Confidence: price.ConfidenceMedium, Listings: 6, Like: 6, Compared: sortByDivine(compared)}

	// In exalted: the ex listing as quoted, the divine ones converted.
	vm := final(res)
	if !vm.setUnit(price.UnitExalted) {
		t.Fatal("setUnit")
	}
	if got := vm.answer().Asks.Rows; len(got) != 3 || got[0].Prices != "2,350 ex" || got[1].Prices != "1,375–1,960 ex" {
		t.Errorf("price ranges in ex: %v", got)
	}
	var rows []string
	for _, l := range vm.listingLines(testNow) {
		if l.Heading == "" {
			rows = append(rows, l.Row.Price+" "+l.Row.Unit)
		}
	}
	if !contains(rows, "1,375 ex") || !contains(rows, "1,960 ex") {
		t.Errorf("listing rows in ex: %q", rows)
	}
	// In divine: the divine ones as quoted, the ex one converted (7.02 div).
	vm = final(res)
	if got := vm.answer().Asks.Rows; len(got) != 3 || got[0].Prices != "12 div" || got[1].Prices != "7.02–10 div" {
		t.Errorf("price ranges in div: %v", got)
	}

	// The tooltip's price.
	for _, tt := range []struct {
		l    price.Listing
		unit price.Unit
		want string
	}{
		{exl(1375, price.StandingBetter), price.UnitExalted, "1,375 ex"},
		{cl(10, price.StandingBetter), price.UnitExalted, "1,960 ex"},
		{cl(10, price.StandingBetter), price.UnitDivine, "10 div"},
	} {
		tt.l.Item = &price.ItemSummary{Name: "Skull Whorl", BaseType: "Topaz Ring", Rarity: "Rare"}
		v := buildTooltip(tt.l, nil, price.Comparison{}, false, tt.unit, testRates, testNow)
		if v.Price != tt.want {
			t.Errorf("tooltip %v in %s: %q want %q", tt.l.Amount, tt.unit, v.Price, tt.want)
		}
	}

	// A market headline and what backs it.
	market := func(h price.Amount) *price.Result {
		return &price.Result{Headline: h, Basis: price.BasisMarket, HeadlineSource: price.SourceNinja,
			Sources: []price.SourceResult{
				{Source: price.SourceNinja, Estimate: h},
				{Source: price.SourceTrade, Estimate: div(11), Low: div(10), High: div(14), Listings: 6},
			}}
	}
	vm = final(market(div(10)))
	a := vm.answer()
	if a.Numeral != "10" || !reflect.DeepEqual(a.Others, []unitLink{{"1,960 ex", price.UnitExalted}, {"308 chaos", price.UnitChaos}}) {
		t.Errorf("market in div: %q %+v", a.Numeral, a.Others)
	}
	if !vm.setUnit(price.UnitExalted) {
		t.Fatal("setUnit market")
	}
	a = vm.answer()
	if a.Numeral != "1,960" || a.Evidence[0] != "Trade listings start at 1,960 ex." {
		t.Errorf("market in ex: %q %q", a.Numeral, a.Evidence)
	}
	if got := sectionLines(vm.details(), "Sources"); !contains(got, "poe.ninja | 1,960 ex | ") {
		t.Errorf("sources rows in ex: %q", got)
	}
	vm = final(market(ex(1375)))
	if a := vm.answer(); a.Numeral != "1,375" {
		t.Errorf("market quoted in ex: %q", a.Numeral)
	}
	if got := sectionLines(vm.details(), "Sources"); !contains(got, "poe.ninja | 1,375 ex | ") {
		t.Errorf("sources rows as quoted: %q", got)
	}

}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}
