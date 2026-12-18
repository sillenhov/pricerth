package profit

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

func TestProfitAgeAndSeller(t *testing.T) {
	for _, age := range []time.Duration{time.Minute, 2 * time.Hour, 13 * time.Hour} {
		p, f := market(t, 10)
		a := p.Source.(Snapshot)
		a[0].Listing.Indexed = p.Now.Add(-age)
		a[0].Listing.Divine = 1
		a[2].Seen = p.Now.Add(-price.ResultTTL + time.Second)
		r, e := p.Scan(t.Context(), f)
		if e != nil || len(r.Results) == 0 || !r.Expires.Equal(p.Now.Add(time.Second)) || (r.Results[0].Group == Recommended) != (age == 2*time.Hour) {
			t.Fatalf("age %v, %d results, expiry %v, %v", age, len(r.Results), r.Expires, e)
		}
		a[2].Listing.Status = price.ListingOwn
		a[2].Listing.Seller = strings.ToUpper(a[0].Listing.Seller)
		if r, e = p.Scan(t.Context(), f); e != nil || r.Checked != 0 {
			t.Fatal("own seller eligible", e)
		}
	}
}

func TestProfitSearchQuery(t *testing.T) {
	f := Default()
	f.Class = "Bows"
	f.Budget = 20
	f.Totals = price.ItemTotals{trade.PseudoEleRes: 32, price.PropTotalDPS: 220}
	item := &parser.Item{Class: f.Class, Rarity: "Rare", BaseType: "Dualstring Bow", Quality: 20, RuneSockets: 2, Properties: map[string]float64{"Physical Damage": 150, "Attacks per Second": 2}}
	for _, it := range []*parser.Item{nil, item} {
		u, e := url.Parse(TradeURL("My League", f, it))
		if e != nil || u.Host != "www.pathofexile.com" || !strings.HasSuffix(u.Path, "My League") {
			t.Fatal(u, e)
		}
		var req trade.SearchRequest
		if e = json.Unmarshal([]byte(u.Query().Get("q")), &req); e != nil {
			t.Fatal(e)
		}
		q := req.Query
		if len(q.Stats) != 1 || len(q.Stats[0].Filters) != 1 || q.Stats[0].Filters[0].ID != trade.PseudoEleRes {
			t.Fatal(q.Stats)
		}
		if it == nil {
			if *q.Filters[trade.GroupTrade].Filters["price"].Max != 20 || *q.Filters[trade.GroupEquipment].Filters["dps"].Min != 220 {
				t.Fatal(q)
			}
		} else if q.Type != item.BaseType || q.Filters[trade.GroupTrade] != nil || *q.Filters[trade.GroupEquipment].Filters["dps"].Min != 270 || *q.Filters[trade.GroupEquipment].Filters["total_augment_sockets"].Min != 2 {
			t.Fatal(q)
		}
	}
}

// Use real engine distributions and the real stat index with synthetic peers.
// Only the prefix outcomes have any finished comparables.
func slamMarket(t testing.TB) (Finder, Filters) {
	t.Helper()
	buf, err := os.ReadFile("../htc/testdata/items/ring_skull_whorl.txt")
	if err != nil {
		t.Fatal(err)
	}
	text, _, _ := strings.Cut(string(buf), "{ Prefix Modifier \"Collector's\"")
	it, err := parser.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := stats.LoadFile("../gamedata/testdata/stats.json")
	if err != nil {
		t.Fatal(err)
	}
	cost := func(_ context.Context, name string) (float64, bool) { return .01, true }
	p, err := craft.NewTargetPlanner(t.Context(), craft.Inputs{Engine: eng, Item: it, CurrencyCost: cost})
	if err != nil {
		t.Fatal(err)
	}
	f := Default()
	f.Class = it.Class
	f.Preset = Slam
	f.Slams = true
	f.Sockets = false
	f.Quality = false
	f.Runes = false
	now := time.Now()
	var data Snapshot
	add := func(peer *parser.Item, v float64) {
		clone := *peer
		clone.Name = fmt.Sprintf("Ring %d", len(data))
		data = append(data, Offer{Listing: price.Listing{Seller: clone.Name, Indexed: now.Add(-time.Hour), Divine: v}, Item: &clone, Seen: now, EvidenceOnly: len(data) > 0})
	}
	for range 6 {
		add(it, 5)
	}
	for _, a := range p.Slams(t.Context()) {
		if a.Step.OmenName == "" || a.Outcomes[0].Added.Side != "prefix" {
			continue
		}
		for i := range a.Outcomes {
			finished, err := p.Preview(a, i)
			if err != nil {
				t.Fatal(err)
			}
			add(finished, 9)
		}
		break
	}
	if len(data) < 10 {
		t.Fatal("no prefix pool")
	}
	return Finder{League: "Example", Engine: eng, Now: now, Source: data, Cost: cost, Summarize: func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, price.Deps{Stats: idx}) }}, f
}
func TestProfitSlamScan(t *testing.T) {
	p, f := slamMarket(t)
	r, e := p.Scan(t.Context(), f)
	if e != nil || len(r.Results) == 0 {
		t.Fatal("no results", e)
	}
	c := r.Results[0]
	t.Logf("offers %d, group %s, %s, coverage %.3f, %d outcomes, %s", r.Offered, c.Group, c.Action(), c.Quote.Coverage, len(c.Outcomes), c.Reason)
	var total float64
	for _, o := range c.Outcomes {
		total += o.Probability
	}
	if c.Group != Recommended || !c.Quote.Complete || math.Abs(total-1) > 1e-8 || c.Quote.Coverage <= 0 || len(c.Outcomes) <= 1 || len(c.Steps) != 2 || !strings.Contains(c.Steps[0].Name, "Omen") || math.Abs(c.Quote.Cost-.02) > 1e-8 || c.Offer.Item == c.Projected {
		t.Fatal(total, c.Quote, c.Steps)
	}
}

func BenchmarkFinderSlam(b *testing.B) {
	p, f := slamMarket(b)
	for b.Loop() {
		r, e := p.Scan(b.Context(), f)
		if e != nil || len(r.Results) == 0 {
			b.Fatal(e)
		}
	}
}
