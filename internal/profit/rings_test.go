package profit

import (
	"context"
	"fmt"
	"math"
	"net/url"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/sources"
)

func TestMarketRingIndex(t *testing.T) {
	var ov sources.NinjaItemOverview
	ov.Core.Primary = "divine"
	index := [4]float64{.6, .1, .1, 2}
	for i, c := range taming {
		line := sources.NinjaItemLine{Name: c.Name, BaseType: c.Base, PrimaryValue: index[i], ListingCount: 3}
		ov.Lines = append(ov.Lines, line)
		line.PrimaryValue = 20
		line.Corrupted = true
		ov.Lines = append(ov.Lines, line)
	}
	var resp sources.Response
	if got := ringIndex(&ov, &resp); got != index {
		t.Fatal(got)
	}
	for _, change := range []func(){
		func() { resp.Stale = true }, func() { resp.Stale = false; ov.Core.Primary = "exalted" },
		func() { ov.Core.Primary = "divine"; ov.Lines[0].ListingCount = 2 },
		func() { ov.Lines[0].ListingCount = 3; ov.Lines = append(ov.Lines, ov.Lines[0]) },
	} {
		change()
		if got := ringIndex(&ov, &resp); got != [4]float64{} {
			t.Fatal("unreliable index", got)
		}
	}
	f := Filters{Budget: .8, MinROI: 1}
	check := func(f Filters, o recipeOffers) []MarketLead {
		m := MarketReview{}
		m.addTaming(o, index, f, 0)
		return m.Leads
	}
	got := check(f, recipeOffers{})
	if len(got) != 1 || math.Abs(got[0].Profit-1) > 1e-8 || got[0].Rings.Source != "poe.ninja index" {
		t.Fatal(got)
	}
	for _, limit := range []Filters{{Budget: .79}, {MaxBuy: .79}, {MinProfit: 1.01}, {MinROI: 1.26}, {MinChance: .01}, {HighOnly: true}} {
		if v := check(limit, recipeOffers{}); len(v) > 0 {
			t.Fatal(limit, v)
		}
	}
	if v := check(f, recipeOffers{keyOf(taming[3]): {"seller": 1.5}}); len(v) > 0 {
		t.Fatal("ignored cheaper finish", v)
	}
	for i, c := range taming {
		u, err := url.Parse(got[0].Rings.URL(i, "My league"))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query().Get("q")
		if !strings.Contains(u.Path, "My league") || !strings.Contains(q, c.Name) || !strings.Contains(q, c.Base) || !strings.Contains(q, `"sanctified":{"option":"false"}`) || strings.Contains(q, `"price"`) {
			t.Fatal(u, q)
		}
	}
}

func TestMarketTamingUsesIndependentRecentOffers(t *testing.T) {
	now := time.Now()
	f := Filters{Criteria: Criteria{Class: "Helmets"}, Budget: 20}
	local := Local{Now: now, League: "League", Markets: &MarketReview{}, Presets: []Strategy{{Name: "Helmet", Filters: f}}}
	for i, c := range taming {
		for j, seller := range []string{"one", "two", "three", "ONE", "me", "late", "bad", "bad2", "bad3", "unknown", ""} {
			summary := &price.ItemSummary{Class: c.Class, BaseType: c.Base, Name: c.Name, Rarity: c.Rarity}
			v := 0.1
			if j < 3 {
				v = []float64{9, 1, 1, 33}[i] + float64(j)
			}
			l := price.Listing{Item: summary, Seller: seller, Divine: v, ID: fmt.Sprintf("ring-%d-%d", i, j)}
			seen := now
			switch seller {
			case "ONE":
				l.Divine = 100
			case "me":
				l.Status = price.ListingOwn
			case "late":
				seen = now.Add(-price.ResultTTL)
			case "bad":
				summary.Corrupted = true
			case "bad2":
				summary.Mirrored = true
			case "bad3":
				summary.Sanctified = true
			case "unknown":
				summary.Uncertain = true
			}
			local.Market = append(local.Market, Offer{Listing: l, Seen: seen})
		}
	}
	run := func() Report {
		finder := Finder{League: local.League, Now: now, Source: local}
		r, err := finder.Scan(context.Background(), f)
		if err != nil {
			t.Fatal(err)
		}
		if r.Checked != 0 || len(r.Results) > 0 || r.Offered != 0 {
			t.Fatal("mixed market leads and listings", r)
		}
		return r
	}
	// Case variants must not manufacture a third seller.
	local.Market[2].Listing.Seller = "One"
	if r := run(); len(r.Markets.Leads) != 0 {
		t.Fatal(r.Markets)
	}
	local.Market[2].Listing.Seller = "three"
	f.Budget = 15
	// The total buy is 11 + 3 + 3. Individual rings fit a budget of 15.
	if r := run(); len(r.Markets.Leads) != 0 {
		t.Fatal("exceeded combined budget")
	}
	f.Budget = 17
	r := run()
	if len(r.Markets.Leads) != 1 {
		t.Fatal(r.Markets)
	}
	v := r.Markets.Leads[0]
	if v.Cost != 17 || math.Abs(v.Profit-12.7) > .00001 || v.Rings.Prices != [4]float64{11, 3, 3, 33} {
		t.Fatal(v, *v.Rings)
	}
	local.Markets = nil
	if r := run(); len(r.Markets.Leads) > 0 {
		t.Fatal("market review must be opt-in")
	}
}
