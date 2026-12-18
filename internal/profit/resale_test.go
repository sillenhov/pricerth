package profit

import (
	"fmt"
	"math"
	"pricerth/internal/price"
	"pricerth/internal/trade"
	"slices"
	"testing"
	"time"
)

func TestProfitCatalog(t *testing.T) {
	for _, pair := range [][2]string{{"Andvarius", "Rings"}, {"Ancestral Tiara", "Helmets"}, {"Ancestral Cry", "Gems"}, {"Divine Orb", "Stackable Currency"}, {"Thawing Charm", "Charms"}, {"Against the Darkness", "Jewels"}, {"Urn Relic", "Relics"}, {"Ornate Wombgift", "Wombgifts"}} {
		name, want := pair[0], pair[1]
		c, ok := ResolveItem(name)
		if !ok || c.Class != want || c.Base == "" {
			t.Error(name, c)
			continue
		}
		if d, ok := ResolveItem(c.Label()); !ok || d.Base != c.Base || d.Name != c.Name {
			t.Error("could not reopen", c)
		}
		if got := classOf(trade.ItemDetails{BaseType: c.Base}); got != want {
			t.Error(name, got)
		}
	}
	if !slices.Contains(Matches("dvar"), "Andvarius") {
		t.Fatal(Matches("dvar"))
	}
	c, _ := ResolveItem("andvarius")
	f := Default()
	f.Criteria = c
	q := marketRequest(f, nil).Query
	if q.Name != "Andvarius" || q.Type != "Gold Ring" || q.Filters[trade.GroupType].Filters["rarity"].Option != "unique" || q.Filters[trade.GroupMisc] != nil {
		t.Fatal(q)
	}
	if f.Matches(&price.ItemSummary{Class: c.Class, BaseType: c.Base, Rarity: "Unique", Name: "Another"}) {
		t.Fatal("mixed uniques")
	}
	if !(Criteria{Class: "Armour"}).Matches(&price.ItemSummary{Class: "Helmets", Rarity: "Normal"}) {
		t.Fatal("armour parent")
	}
}
func TestProfitStack(t *testing.T) {
	now := time.Now()
	var offers Snapshot
	for i, ask := range []float64{4, 8, 8, 9, 10} {
		id := fmt.Sprint(i)
		v := trade.FetchResult{ID: id, Item: trade.ItemDetails{BaseType: "Exalted Orb", StackSize: 10, Rarity: "Currency"}}
		v.Listing.Account.Name = "seller " + id
		v.Listing.Price = &trade.Price{Amount: ask, Currency: "divine"}
		l, ok := price.MarketListing(v, classOf(v.Item), price.Deps{}, price.Rates{})
		if !ok || l.Divine != ask/10 {
			t.Fatal(l)
		}
		offers = append(offers, Offer{Listing: l, Seen: now})
	}
	f := Default()
	f.Budget = 4
	finder := Finder{League: "Example", Now: now, Source: offers}
	r, e := finder.Scan(t.Context(), f)
	if e != nil || r.Checked != 1 || r.OverBudget != 4 || len(r.Results) != 1 || r.Results[0].Group != Recommended {
		t.Fatal(e, r)
	}
	c := r.Results[0]
	if c.Quote.Investment != 4 || c.Quote.Conservative != 4 || c.Offer.Item != nil || c.Quote.Sellers != 3 || offers[0].Listing.Divine != .4 {
		t.Fatal(c)
	}
	f.Budget = 3.99
	if r, e := finder.Scan(t.Context(), f); e != nil || r.Checked != 0 {
		t.Fatal(e, r)
	}
	f.Budget = 4
	offers[1].Listing.Stack = 1
	offers[2].Listing.Seller = "SELLER 0"
	if r, e := finder.Scan(t.Context(), f); e != nil || len(r.Results) == 0 || r.Results[0].Group != Missing {
		t.Fatal(e, r)
	}
}
func TestProfitGemResale(t *testing.T) {
	now := time.Now()
	var offers Snapshot
	for i, n := range []int{20, 20, 20, 20, 19} {
		id := fmt.Sprint(i)
		v := trade.FetchResult{ID: id, Item: trade.ItemDetails{BaseType: "Ancestral Cry", Rarity: "Gem", Properties: []trade.ItemProperty{{Name: "Level", Values: []trade.PropertyValue{{Text: fmt.Sprint(n)}}}}}}
		v.Listing.Account.Name = "seller " + id
		v.Listing.Price = &trade.Price{Amount: 9, Currency: "divine"}
		if i == 0 {
			v.Listing.Price.Amount = 5
		}
		l, ok := price.MarketListing(v, classOf(v.Item), price.Deps{}, price.Rates{})
		if !ok || l.Item.GemLevel != n {
			t.Fatal(l)
		}
		offers = append(offers, Offer{Listing: l, Seen: now})
	}
	f := Default()
	f.Budget = 5
	f.Class = "Gems"
	f.Totals = price.ItemTotals{"Gem level": 20}
	f.Finish = price.ItemTotals{"Gem level": 20}
	probe, ok := comparisonProbe(offers, f, f.Criteria)
	q := probe.query(f).Query
	if !ok || !probe.AsIs || q.Filters[trade.GroupTrade] != nil || *q.Filters[trade.GroupMisc].Filters["gem_level"].Min != 20 || q.Filters[trade.GroupType].Filters["quality"].Min != nil {
		t.Fatal(q)
	}
	finder := Finder{League: "Example", Now: now, Source: offers}
	for _, change := range []func(*price.ItemSummary){nil, func(s *price.ItemSummary) { s.Sockets++ }, func(s *price.ItemSummary) { s.Corrupted = true }, func(s *price.ItemSummary) { s.Quality = 20 }, func(s *price.ItemSummary) { s.GemLevel = 19 }} {
		s := offers[1].Listing.Item
		saved := *s
		if change != nil {
			change(s)
		}
		r, e := finder.Scan(t.Context(), f)
		if e != nil || len(r.Results) != 1 || (r.Results[0].Group == Recommended) != (change == nil) {
			t.Fatal(e, r)
		}
		*s = saved
	}
	f.Finish["Gem level"] = 21
	if r, e := finder.Scan(t.Context(), f); e != nil || len(r.Results) != 0 {
		t.Fatal(e, r)
	}
}
func TestProfitPresetRandomRecipe(t *testing.T) {
	p, f := slamMarket(t)
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) == 0 {
		t.Fatal(e)
	}
	first := r.Results[0]
	st := FromChoice(first, f)
	if !st.Filters.Slams || len(st.Filters.Sequence) != 2 {
		t.Fatal(st)
	}
	r, e = p.Scan(t.Context(), st.Filters)
	if e != nil || len(r.Results) != 1 {
		t.Fatal(e, len(r.Results))
	}
	c := r.Results[0]
	if c.Paths() != first.Paths() || c.Group != Recommended || c.Quote.Coverage != first.Quote.Coverage || math.Abs(c.Quote.Cost-.02) > 1e-8 {
		t.Fatal(c.Reason, c.Quote, c.Steps)
	}
	st.Filters.Budget = 5.015
	if r, e = p.Scan(t.Context(), st.Filters); e != nil || len(r.Results) != 1 || r.Results[0].Group != Missing {
		t.Fatal(e, r)
	}
}
