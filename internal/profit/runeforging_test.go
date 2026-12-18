package profit

import (
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/sources"
)

func TestRuneforging(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	h := bodyHistory()
	for _, x := range h {
		delete(x, currencyPath+"CurrencyEssenceLife")
		x[verisiumID] = currencyTrades{exalted: exchangeVolume{5000, 135}}
		x[medvedID] = currencyTrades{exalted: exchangeVolume{120, 40}}
	}
	h[2][verisiumID] = currencyTrades{exalted: exchangeVolume{5000, 160}}
	m := reviewExchange(h, time.Now(), rates, exchangeLimits{})
	r := forgeRecipes[0]
	var ov sources.NinjaItemOverview
	ov.Core.Primary = "divine"
	ov.Lines = []sources.NinjaItemLine{
		{Name: r.Name, BaseType: r.Base, PrimaryValue: .011, ListingCount: 100},
		{Name: r.Name, BaseType: r.Upgrade, PrimaryValue: .519, ListingCount: 40},
		{Name: r.Name, BaseType: r.Upgrade, PrimaryValue: .05, ListingCount: 100, Corrupted: true},
		{Name: r.Name, BaseType: r.Upgrade, PrimaryValue: .05, ListingCount: 100, Variant: "other"},
	}
	var resp sources.Response
	f := Filters{Budget: .1, MaxBuy: .02, MaxCraft: .08, MinROI: 1, MinProfit: .15}
	check := func(filters Filters, offers recipeOffers, band int) []MarketLead {
		review := m
		review.indexForges(&ov, &resp)
		review.addForges(offers, rates, filters, band)
		return review.Leads
	}
	got := check(f, nil, 3)
	if len(got) != 1 {
		t.Fatal(got)
	}
	v := got[0]
	p := v.Forge
	if p == nil || p.Start != .02 || p.Ore != .07 || p.Crest != .01 || p.Verisium != 205 || math.Abs(v.Cost-.10) > 1e-9 || v.Proceeds != .25 || math.Abs(v.Profit-.15) > 1e-9 {
		t.Fatal(v, p)
	}
	for _, limit := range []Filters{{Budget: .099}, {MaxBuy: .019}, {MaxCraft: .079}, {MinProfit: .151}, {MinROI: 1.51}, {MinChance: .01}, {HighOnly: true}} {
		if got := check(limit, nil, 0); len(got) > 0 {
			t.Fatal(limit, got)
		}
	}
	if got := check(f, nil, 1); len(got) > 0 {
		t.Fatal("wrong purchase band", got)
	}
	out := keyOf(r.item(true))
	in := keyOf(r.item(false))
	if got := check(Filters{}, recipeOffers{out: {"one": .39}}, 0); len(got) > 0 {
		t.Fatal("cheap competitor", got)
	}
	if got := check(f, recipeOffers{in: {"one": .01, "two": .02, "three": .04}}, 0); len(got) > 0 {
		t.Fatal("expensive base", got)
	}
	if got := check(Filters{}, recipeOffers{out: {"one": 2}}, 0); len(got) != 1 || got[0].Proceeds != .25 {
		t.Fatal("inflated index", got)
	}
	for _, pair := range [][2]float64{{.07, .62}, {.05, .58}} {
		ov.Lines[0].PrimaryValue, ov.Lines[1].PrimaryValue = pair[0], pair[1]
		if got := check(Filters{}, nil, 0); len(got) != 1 || got[0].Forge.Start != pair[0] || got[0].Proceeds != pair[1]/2 {
			t.Fatal("whole exalt price changed on conversion", got)
		}
	}
	ov.Lines[0].PrimaryValue, ov.Lines[1].PrimaryValue = .011, .519
	resp.Stale = true
	if got := check(f, nil, 0); len(got) > 0 {
		t.Fatal("stale", got)
	}
	resp.Stale = false
	ov.Lines[1].ListingCount = 39
	if got := check(f, nil, 0); len(got) > 0 {
		t.Fatal("thin output", got)
	}
	ov.Lines[1].ListingCount = 40
	ov.Lines = append(ov.Lines, ov.Lines[0])
	if got := check(f, nil, 0); len(got) > 0 {
		t.Fatal("ambiguous input", got)
	}
	ov.Lines = ov.Lines[:2]
	h[2][verisiumID] = currencyTrades{exalted: exchangeVolume{614, 13}}
	m = reviewExchange(h, time.Now(), rates, exchangeLimits{})
	if got := check(f, nil, 0); len(got) > 0 {
		t.Fatal("thin ore volume", got)
	}
	delete(h[3], medvedID)
	m = reviewExchange(h, time.Now(), rates, exchangeLimits{})
	if m.hasForgeMaterials() {
		t.Fatal("missing crest")
	}
}

func TestForgeRecipeSearches(t *testing.T) {
	o := newRecipeOffers()
	for _, r := range forgeRecipes {
		for _, finished := range []bool{false, true} {
			c := r.item(finished)
			u, err := url.Parse(r.URL(finished, "Test realm"))
			if err != nil {
				t.Fatal(err)
			}
			q := u.Query().Get("q")
			for _, needle := range []string{c.Name, `"type":"` + c.Base + `"`, `"sanctified":{"option":"false"}`, `"corrupted":{"option":"false"}`, `"mirrored":{"option":"false"}`} {
				if !strings.Contains(q, needle) || strings.Contains(q, `"price"`) {
					t.Fatal(c, needle, q)
				}
			}
			l := price.Listing{Item: &price.ItemSummary{Class: c.Class, Name: c.Name, BaseType: c.Base, Rarity: "Unique"}, Seller: "one", Divine: .04}
			part, ok := o.match(l)
			if !ok {
				t.Fatal(c)
			}
			o.add(part, l)
			l.Seller = "ONE"
			l.Divine = .02
			o.add(part, l)
			if asks := o.asks(c); len(asks) != 1 || asks[0] != .02 {
				t.Fatal(asks)
			}
			l.Item.Sanctified = true
			if _, ok := o.match(l); ok {
				t.Fatal("sanctified item")
			}
		}
	}
}
