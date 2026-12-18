package profit

import (
	"context"
	"math"
	"net/url"
	"strings"
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestProfitCurrenciesOnTrade(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 200, ChaosPerDivine: 20}
	f := Default()
	f.Units = LimitUnits{Default: price.UnitExalted, MaxBuy: price.UnitChaos, MaxCraft: price.UnitDivine}
	f.Budget, f.MaxBuy, f.MaxCraft, f.MinProfit = 50, 1.5, .04, 2
	got, err := f.Divines(rates)
	if err != nil || got.Budget != .25 || got.MaxBuy != .075 || got.MaxCraft != .04 || got.MinProfit != .01 {
		t.Fatal(got, err)
	}
	if f.Budget != 50 || f.MaxBuy != 1.5 {
		t.Fatal("mutated the saved limits")
	}
	p := Probe{Criteria: f.Criteria, Band: 2}
	q := p.query(got).Query.Filters[trade.GroupTrade].Filters["price"]
	if q.Option != "chaos" || *q.Min != .5 || *q.Max != 1 {
		t.Fatal(q)
	}
	if lo, hi, _ := p.band(got); math.Abs(lo-.025) > 1e-10 || math.Abs(hi-.05) > 1e-10 {
		t.Fatal("exchange lot bounds should be in divines", lo, hi)
	}
	if link, err := p.PurchaseURL("Test", f, rates); err != nil || link != p.URL("Test", got) {
		t.Error("different browser and live queries", err)
	}
	if _, err := p.PurchaseURL("Test", f, price.Rates{}); err == nil {
		t.Error("compared ex and chaos without rates")
	}
	p.Finished = true
	if g := p.query(got).Query.Filters[trade.GroupTrade]; g != nil && g.Filters["price"].Max != nil {
		t.Error("capped comparison prices")
	}
	p.Finished, p.Band, f.MaxBuy = false, 0, 0
	link, err := p.PurchaseURL("Test", f, price.Rates{})
	raw, _ := url.QueryUnescape(link)
	if err != nil || !strings.Contains(raw, `"option":"exalted"`) || !strings.Contains(raw, `"max":50`) {
		t.Error(raw, err)
	}
	for _, missing := range []price.Rates{{}, {ChaosPerDivine: 20}, {ExaltedPerDivine: math.NaN()}, {ExaltedPerDivine: math.Inf(1)}} {
		if _, e := f.Divines(missing); e == nil {
			t.Error("unavailable budget rate treated as unlimited")
		}
	}
}

func TestProfitCurrencyPresets(t *testing.T) {
	saved, shared := Default(), Default()
	saved.Units.Default, saved.Budget, saved.MaxBuy, saved.MaxCraft = price.UnitChaos, 10, 4, .25
	shared.Units.Default, shared.Budget, shared.MinProfit, shared.MaxCraft = price.UnitExalted, 30, 2, 5
	b := PresetBatch{Saved: []Strategy{{"Mine", saved}}}
	for _, perDiv := range []float64{200, 400} {
		rates := price.Rates{ExaltedPerDivine: perDiv, ChaosPerDivine: 20}
		global, err := shared.Divines(rates)
		if err != nil {
			t.Fatal(err)
		}
		list, err := b.resolve(global, rates)
		if err != nil {
			t.Fatal(err)
		}
		f := list[0].Filters
		if f.Budget != 30/perDiv || f.MaxBuy != .2 || f.MaxCraft != .0125 || f.MinProfit != .05 || f.tradeLimit() != (price.Amount{Unit: price.UnitExalted, Value: 30}) {
			t.Error("saved and common caps", f)
		}
		for _, x := range list[1:] {
			if x.Filters.MinProfit != 2/perDiv || x.Filters.tradeLimit().Unit != price.UnitExalted {
				t.Error("built-in preset reverted to divine", x)
			}
		}
	}
	if _, err := b.resolve(Default(), price.Rates{ExaltedPerDivine: 200}); err == nil || !strings.Contains(err.Error(), "Mine") {
		t.Error("should identify the unpriced preset", err)
	}
	if b.Saved[0].Filters.Budget != 10 {
		t.Fatal("rewrote saved budget")
	}
}

func TestProfitCheapStarter(t *testing.T) {
	// Five ex to buy and four ex to prepare. Two chaos is twenty ex.
	finder, f := market(t, 1)
	rates := price.Rates{ExaltedPerDivine: 200, ChaosPerDivine: 20}
	items := finder.Source.(Snapshot)
	for i := range items {
		l := &items[i].Listing
		l.Amount, l.Currency, l.Divine = 5, "exalted", 0
		if items[i].Item.Quality > 0 {
			l.Amount, l.Currency = 2, "chaos"
		}
	}
	finder.Rates = rates
	finder.Cost = func(context.Context, string) (float64, bool) { return .001, true }
	finder.Source = Local{League: finder.League, Now: finder.Now, Rates: rates, Imports: items}
	f.Units = LimitUnits{Default: price.UnitExalted, MaxCraft: price.UnitChaos}
	f.Budget, f.MaxBuy, f.MaxCraft, f.MinProfit, f.MinROI = 9, 5, .4, 0, 1
	res, err := finder.Scan(t.Context(), f)
	if err != nil || len(res.Results) != 1 || res.Results[0].Group != Recommended {
		t.Fatalf("no cheap preparation: %v, %d results, %d below", err, len(res.Results), res.Below)
	}
	q := res.Results[0].Quote
	if math.Abs(q.Investment*200-9) > 1e-9 || math.Abs(q.Conservative*200-11) > 1e-9 || q.ROI < 1.22 || q.ROI > 1.23 || math.Abs(q.MaxBuy*200-5) > 1e-9 {
		t.Error(q)
	}
	for _, change := range []func(*Filters){
		func(f *Filters) { f.Budget = 8.99 },
		func(f *Filters) { f.MaxBuy = 4.99 },
		func(f *Filters) { f.MaxCraft = .39 },
		func(f *Filters) { f.MinProfit = 12 },
		func(f *Filters) { f.MinROI = 1.5 },
	} {
		limits := f
		change(&limits)
		if r, err := finder.Scan(t.Context(), limits); err != nil || len(r.Results) > 0 && r.Results[0].Group == Recommended {
			t.Error("ignored spending or profit target", limits, err)
		}
	}
	if items[0].Listing.Divine != 0 {
		t.Error("converted import in place")
	}
	if _, err := (Local{Imports: items}).Offers(t.Context(), f); err == nil {
		t.Error("unpriced import")
	}
}
