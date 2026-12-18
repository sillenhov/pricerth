package profit

import (
	"math"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func cannonAt(physical, speed float64, quality, sockets int) *parser.Item {
	return &parser.Item{Class: "Crossbows", BaseType: "Trarthan Cannon", Rarity: parser.RarityRare, ItemLevel: 80, Quality: quality, RuneSockets: sockets, Properties: map[string]float64{"Physical Damage": physical, "Attacks per Second": speed, "Critical Hit Chance": 5}}
}

func TestCannonCrossCurrencyBudget(t *testing.T) {
	f := physicalCannon().Filters
	f.Budget = 1
	c, ok := ResolveItem(f.Base)
	if !ok || c.Class != f.Class {
		t.Fatal(c, ok)
	}
	probe := Probe{Criteria: f.Criteria}
	q := probe.query(f).Query
	if q.Filters[trade.GroupTrade] != nil || *q.Filters[trade.GroupEquipment].Filters["pdps"].Min != 636 || *q.Filters[trade.GroupEquipment].Filters["total_augment_sockets"].Max != 0 {
		t.Fatal(q)
	}
	probe.Band = 2
	if v := probe.query(f).Query.Filters[trade.GroupTrade].Filters["price"]; v.Option != "divine" || *v.Max != 2.0/3 {
		t.Fatal(v)
	}
	now := time.Now()
	it := cannonAt(382, 1.4, 0, 0)
	sum := price.CandidateSummary(it, price.Deps{})
	sum.SlotsKnown = true
	rates := price.Rates{ExaltedPerDivine: 270, ChaosPerDivine: 18}
	local := Local{Now: now, Rates: rates, Market: Snapshot{
		{Seen: now, Item: it, Listing: price.Listing{Item: sum, Seller: "one", Amount: 9, Currency: "chaos"}},
		{Seen: now, Item: it, Listing: price.Listing{Item: sum, Seller: "two", Amount: 300, Currency: "exalted"}},
	}}
	search, e := (Finder{Source: local, League: "Example", Now: now, Rates: rates}).Begin(t.Context(), f)
	if e != nil || search.Report.OverBudget != 1 || len(search.queue) != 1 || search.queue[0].Listing.Divine != .5 {
		t.Fatal(e, search.Report, len(search.queue))
	}
	other, ok := comparisonProbe(search.queue, f, f.Criteria)
	if !ok || !other.Finished || other.Criteria.Totals[price.PropPhysicalDPS] != 665 || f.Finish[price.PropPhysicalDPS] != 700 {
		t.Fatal(other, f)
	}
}

func TestCannonManualLead(t *testing.T) {
	item := cannonAt(517.33, 1.4, 20, 2)
	weapon := func(physical, speed float64) *price.ItemSummary {
		s := price.CandidateSummary(cannonAt(physical, speed, 20, 2), price.Deps{})
		s.SlotsKnown, s.SocketContentsKnown, s.OccupiedSockets = true, true, 2
		return s
	}
	target := weapon(517.33, 1.4)
	peer1 := price.Listing{Item: weapon(521, 1.4), Seller: "one", Divine: 10}
	peer2 := price.Listing{Item: weapon(519, 1.4), Seller: "two", Divine: 12}
	third := price.Listing{Item: weapon(514, 1.4), Seller: "three", Divine: 8}
	competitor := price.Listing{Item: weapon(417, 1.67), Seller: "four", Divine: 3}
	child := &position{item: item, summary: target, ask: price.Benchmark{Peers: []price.Listing{peer1, peer2}, Near: 2, Sellers: 4}}
	check := func(f Filters, extra ...price.Listing) *Choice {
		p := plan{filters: f, offer: Offer{Listing: price.Listing{Seller: "start", Divine: .5}}, peers: finishes(append([]price.Listing{peer1, peer2}, extra...))}
		p.considerLead(price.Benchmark{}, []Step{{Material: "Greater Iron Rune", Count: 2, Known: true, Cost: .18}}, child)
		return p.lead
	}
	f := physicalCannon().Filters
	f.Budget = 1
	c := check(f, third, competitor)
	if c == nil || c.Group != Lead || c.Quote.Low != 3 || c.Quote.Sellers != 3 || math.Abs(c.Quote.Conservative-2.32) > 1e-8 || c.Quote.Coverage != 0 || !strings.Contains(c.Reason, "Two full matches") || !strings.Contains(c.Reason, "696 physical DPS") || len(child.ask.Peers) != 2 || c.Outcomes[0].Market.Supported {
		t.Fatal(c)
	}
	if check(f, competitor) != nil {
		t.Error("two sellers and a weaker alternative are insufficient")
	}
	for _, edit := range []func(*price.Listing){
		func(l *price.Listing) { l.Seller = "ONE" }, func(l *price.Listing) { l.Seller = "START" }, func(l *price.Listing) { l.Divine = 11 },
		func(l *price.Listing) { l.Item = weapon(480, 1.5) }, func(l *price.Listing) { l.Item = weapon(490, 1.4) },
		func(l *price.Listing) { l.Item = weapon(514, 1.4); l.Item.Quality = 18 }, func(l *price.Listing) { l.Status = price.ListingNotCompared },
		func(l *price.Listing) {
			l.Item = weapon(514, 1.4)
			for i := range l.Item.Printed {
				if l.Item.Printed[i].Name == "Critical Hit Chance" {
					l.Item.Printed[i].Value = 7
				}
			}
		},
	} {
		l := third
		edit(&l)
		if check(f, l, competitor) != nil {
			t.Fatal("unconfirmed seller", l)
		}
	}
	for _, edit := range []func(*Filters){func(x *Filters) { x.Budget = .67 }, func(x *Filters) { x.MinProfit = 2.4 }, func(x *Filters) { x.HighOnly = true }, func(x *Filters) { x.MinChance = .1 }, func(x *Filters) { x.Slams = true }, func(x *Filters) { x.Finish = nil }} {
		x := f
		edit(&x)
		if check(x, third, competitor) != nil {
			t.Fatal(x)
		}
	}
}
