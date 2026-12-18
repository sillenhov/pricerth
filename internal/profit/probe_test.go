package profit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestProfitProbeEmptyCache(t *testing.T) {
	var ids []string
	for i := range 43 {
		ids = append(ids, fmt.Sprint(i))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var req trade.SearchRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			g := req.Query.Filters
			if g[trade.GroupType].Filters["category"].Option != "armour.helmet" || *g[trade.GroupType].Filters["quality"].Max != 0 || *g[trade.GroupTrade].Filters["price"].Min != 10 || *g[trade.GroupTrade].Filters["price"].Max != 20 {
				t.Error(g)
			}
			json.NewEncoder(w).Encode(trade.SearchResponse{ID: "test", Total: 200, Result: ids})
			return
		}
		var replies []trade.FetchResult
		for _, id := range strings.Split(strings.TrimPrefix(r.URL.Path, "/api/trade2/fetch/"), ",") {
			v := trade.FetchResult{ID: id, Item: trade.ItemDetails{BaseType: "Ancestral Tiara", ItemLevel: 80, Rarity: "Rare"}}
			v.Listing.Account.Name = "seller " + id
			v.Listing.Price = &trade.Price{Amount: 15, Currency: "divine"}
			if id == "13" {
				v.Item.ItemLevel = 20
			}
			replies = append(replies, v)
		}
		json.NewEncoder(w).Encode(map[string]any{"result": replies})
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	f := Default()
	f.Class = "Helmets"
	f.Budget = 30
	f.NoQuality = true
	f.Level = 50
	l := Local{League: "Test", Request: &Probe{Criteria: f.Criteria, Band: 2}}
	l.fetch(t.Context(), liveMarket{client: client}, f)
	l.Now = time.Now()
	finder := Finder{Source: l, League: l.League, Now: l.Now}
	r, e := finder.Scan(t.Context(), f)
	if e != nil || len(l.Market) != 43 || r.Checked != 42 || r.Filtered != 1 || r.Coverage.Total != 200 || !r.Coverage.Incomplete() || r.Coverage.Problem != "" {
		t.Fatal(e, r.Checked, r.Filtered, r.Coverage)
	}
	if l.Market[0].Listing.Seller == "seller 0" {
		t.Fatal("raw seller")
	}
}
func TestProfitProbeLimits(t *testing.T) {
	for _, code := range []int{403, 429, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "15"); w.WriteHeader(code) }))
		client := trade.NewClient(srv.Client(), "test", "", nil)
		client.BaseURL = srv.URL
		m := liveMarket{client: client}
		list, c := m.search(context.Background(), "League", price.Rates{}, Default(), Probe{Criteria: Default().Criteria})
		srv.Close()
		if len(list) > 0 || c.Problem == "" || !c.Incomplete() {
			t.Fatal(code, c)
		}
	}
}

func TestProfitProbePaired(t *testing.T) {
	f := Ideas()[0].Filters
	f.Budget = 25
	q := Probe{Criteria: f.Criteria}.query(f).Query
	if *q.Filters[trade.GroupEquipment].Filters["es"].Min != 480 {
		t.Fatal("unscaled trade minimum")
	}
	details := trade.ItemDetails{ItemLevel: 80, Rarity: "Rare", BaseType: "Assassin Garb", Mods: map[string][]trade.ItemMod{"explicitMods": {{Description: "+10 to Dexterity", Affixes: []trade.ModAffix{{Name: "of Test", Tier: "S2"}}}}}}
	v := trade.FetchResult{ID: "fictional", Item: details}
	v.Listing.Account.Name = "seller"
	v.Listing.Price = &trade.Price{Currency: "divine", Amount: 10}
	l, ok := price.MarketListing(v, f.Class, price.Deps{}, price.Rates{})
	if !ok || l.Item.CraftCopy() == nil {
		t.Fatal("missing copy")
	}
	l.Item.Printed = []price.ItemProp{{Name: "Energy Shield", Value: 430}}
	l.Item.Props = []price.ItemProp{{Name: "Energy Shield", Value: 516}}
	probe, ok := comparisonProbe(Snapshot{{Listing: l}}, f, f.Criteria)
	if !ok || !probe.Finished {
		t.Fatal("missing finish")
	}
	q = probe.query(f).Query
	if q.Type != "Assassin Garb" || q.Filters[trade.GroupTrade] != nil || *q.Filters[trade.GroupType].Filters["quality"].Min != 20 {
		t.Fatal(q)
	}
}

func TestProfitProbeBulkExchange(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req trade.ExchangeRequest
		if e := json.NewDecoder(r.Body).Decode(&req); e != nil || len(req.Query.Have) != 1 || len(req.Query.Want) != 1 || req.Query.Have[0] != "divine" || req.Query.Want[0] != "exalted" {
			t.Error(e, req)
			w.WriteHeader(400)
			return
		}
		reply := trade.ExchangeResponse{ID: "test", Total: 7, Result: trade.ExchangeResults{}}
		for i, n := range []float64{4, 8, 8, 9, 10, 1, 1} {
			key := fmt.Sprint(i)
			off := trade.ExchangeOffer{
				Exchange: trade.ExchangeSide{Currency: "divine", Amount: n},
				Item:     trade.ExchangeSide{Currency: "exalted", Amount: 10, Stock: 17},
			}
			if i == 5 {
				off.Item.Stock = 9
			}
			if i == 6 {
				off.Exchange.Currency = "chaos"
			}
			v := &trade.ExchangeResult{ID: key}
			v.Listing.Account.Name = "seller " + key
			v.Listing.Offers = []trade.ExchangeOffer{off}
			reply.Result[key] = v
		}
		json.NewEncoder(w).Encode(reply)
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", nil)
	client.BaseURL = srv.URL
	m := liveMarket{client: client}
	f := Default()
	f.Criteria, _ = ResolveItem("Exalted Orb")
	f.Budget = 5
	p := Probe{Criteria: f.Criteria, Compare: true}
	offers, c := m.exchange(t.Context(), "Example", price.Rates{}, f, p, "exalted")
	if c.Fetched != 5 || c.Total != 7 || c.Returned != 7 || c.Rejected != 2 || len(offers) != 5 || !c.Incomplete() {
		t.Fatal(c)
	}
	finder := Finder{League: "Example", Source: offers}
	r, e := finder.Scan(t.Context(), f)
	if e != nil || len(r.Results) != 1 || r.OverBudget != 4 {
		t.Fatal(e, r)
	}
	v := r.Results[0]
	if v.Group != Recommended || v.Quote.Conservative != 4 || v.Quote.Investment != 4 || v.Offer.Listing.Stack != 10 || v.Offer.Listing.Stock != 17 || strings.Contains(v.Offer.Listing.Seller, "seller") || v.Offer.MarketURL != trade.ExchangeURL("Example", "test") {
		t.Error(v)
	}
	if got, c := m.exchange(t.Context(), "Example", price.Rates{}, f, p, "divine"); len(got) > 0 || c.Problem == "" {
		t.Fatal("missing conversion rate accepted")
	}
}

func TestProfitProbeBandAndCoverage(t *testing.T) {
	f := Default()
	f.Budget, f.MaxBuy = 30, 12
	p := Probe{Criteria: f.Criteria, Band: 2}
	low, high, ok := p.band(f)
	if !ok || low != 4 || high != 8 {
		t.Fatal(low, high)
	}
	p.Finished = true
	if _, _, ok = p.band(f); ok {
		t.Fatal("purchase limits applied to comparisons")
	}
	c := Coverage{Total: 1000, Returned: 100, Fetched: 91, Rejected: 9, Scope: "Test"}
	if !c.Incomplete() || !strings.Contains(c.Summary(), "91 read of 1000 reported") {
		t.Fatal(c)
	}
}

func TestProfitProbeRemoteFilters(t *testing.T) {
	f := Default()
	f.Criteria = Criteria{Class: "Rings", Rarity: "Rare", Suffixes: 1, ModCount: 5, Totals: price.ItemTotals{"Fire Resistance": 25, "Open suffixes": 1}}
	q := marketRequest(f, nil).Query
	if len(q.Stats) != 1 || len(q.Stats[0].Filters) != 3 {
		t.Fatal(q.Stats)
	}
	checks := map[string]float64{"pseudo.pseudo_total_fire_resistance": 25, "pseudo.pseudo_number_of_affix_mods": 5, "pseudo.pseudo_number_of_empty_suffix_mods": 1}
	for _, v := range q.Stats[0].Filters {
		if v.Value == nil || v.Value.Min == nil || *v.Value.Min != checks[v.ID] {
			t.Fatal(v)
		}
		if v.ID == "pseudo.pseudo_number_of_affix_mods" && (v.Value.Max == nil || *v.Value.Max != 5) {
			t.Fatal(v)
		}
		delete(checks, v.ID)
	}
	if len(checks) > 0 {
		t.Fatal(checks)
	}
	f.Criteria = Criteria{Class: "Tablet", Totals: price.ItemTotals{"Uses remaining": 8}}
	q = marketRequest(f, nil).Query
	if len(q.Stats) != 1 || q.Stats[0].Filters[0].ID != "pseudo.pseudo_number_of_uses_remaining" {
		t.Fatal(q.Stats)
	}
}
