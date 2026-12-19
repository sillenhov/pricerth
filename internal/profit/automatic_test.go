package profit

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestRankedDeals(t *testing.T) {
	v := Choice{Group: Recommended, Offer: Offer{Listing: price.Listing{Item: &price.ItemSummary{BaseType: "Gear"}, Divine: .04}}, Quote: Quote{Known: true, Complete: true, MaxCost: .06, Cost: .01, Conservative: .2}}
	r := Report{Rates: price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10},
		Markets: MarketReview{Leads: []MarketLead{
			{Sell: "Tiny", Cost: .001, Profit: .03, ROI: 30},
			{Sell: "Bigger", Cost: .1, Profit: .21, ROI: 2.1},
			{Sell: "Too expensive", Cost: .11, Profit: 1},
			{Sell: "Loss", Cost: .01, Profit: -1},
			{Sell: "Unknown", Cost: .01, Profit: math.Inf(1)},
		}}, Results: []Choice{v}}
	for _, group := range []string{Lead, Missing, Risk} {
		c := v
		c.Quote.Conservative, c.Group = 99, group
		r.Results = append(r.Results, c)
	}
	for _, amount := range []price.Amount{{Value: .1, Unit: price.UnitDivine}, {Value: 1, Unit: price.UnitChaos}, {Value: 10, Unit: price.UnitExalted}} {
		got := r.Ranked(amount)
		if len(got) != 3 || got[0].Name != "Bigger" || got[1].Name != "Gear" || got[2].Name != "Tiny" || got[1].Spend != .1 {
			t.Fatal(amount, got)
		}
	}
	r.Results[0].Quote.Conservative = .23
	if got := r.Ranked(price.Amount{Value: .10, Unit: price.UnitDivine}); len(got) != 3 || got[0].Listing != &r.Results[0] {
		t.Fatal(got)
	}
	if got := r.Ranked(price.Amount{Value: .09, Unit: price.UnitDivine}); len(got) != 1 || got[0].Name != "Tiny" {
		t.Fatal("relied on average material cost", got)
	}
	r.Rates = price.Rates{}
	for _, amount := range []price.Amount{{}, {Value: 10, Unit: price.UnitChaos}, {Value: math.NaN(), Unit: price.UnitDivine}} {
		if got := r.Ranked(amount); len(got) > 0 {
			t.Fatal(got)
		}
	}
	if r.Markets.Leads[0].Sell != "Tiny" {
		t.Fatal("ranking mutated scan")
	}
}

// The trade response contains the rolled modifiers on each item. A name
// and price alone are insufficient evidence for a Runeforging purchase.
func writeSplinterheart(w http.ResponseWriter, rows []trade.FetchResult) {
	var result []map[string]any
	for _, v := range rows {
		result = append(result, map[string]any{
			"id": v.ID, "listing": v.Listing, "gone": v.Gone,
			"item": map[string]any{
				"name": v.Item.Name, "baseType": v.Item.BaseType, "rarity": v.Item.Rarity, "ilvl": v.Item.ItemLevel,
				"explicitMods": []string{"140% increased Physical Damage", "+60 to Accuracy Rating", "25% increased Projectile Speed"},
			},
		})
	}
	json.NewEncoder(w).Encode(map[string]any{"result": result})
}

func TestAutomaticRechecksIngredientAsks(t *testing.T) {
	const batch = 5
	r := forgeRecipes[0]
	for _, mode := range []string{"fast", "changed", "gone", "cooldown", "error"} {
		t.Run(mode, func(t *testing.T) {
			searches, bases, upgrades := 0, 0, 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					searches++
					var q trade.SearchRequest
					if err := json.NewDecoder(req.Body).Decode(&q); err != nil {
						t.Error(err)
					}
					ids := []string{"a", "b", "c", "d", "e"}
					if q.Query.Type == r.Upgrade {
						ids = []string{"u1", "u2", "u3", "u4", "u5"}
					}
					json.NewEncoder(w).Encode(trade.SearchResponse{ID: q.Query.Type, Total: batch, Result: ids})
					return
				}
				base := req.URL.Query().Get("query")
				ask := 4.
				switch base {
				case r.Upgrade:
					upgrades++
					ask = 70
				case r.Base:
					bases++
					if req.URL.Path != "/api/trade2/fetch/a,b,c,d,e" {
						t.Error("recheck used different offers")
					}
					if bases == 2 && mode == "error" {
						w.Header().Set("Retry-After", "600")
						w.WriteHeader(429)
						return
					}
				default:
					t.Error("wrong query")
				}
				var rows []trade.FetchResult
				for _, id := range strings.Split(strings.TrimPrefix(req.URL.Path, "/api/trade2/fetch/"), ",") {
					v := trade.FetchResult{ID: id, Item: trade.ItemDetails{Name: r.Name, Rarity: "Unique", BaseType: base, ItemLevel: 80}}
					v.Listing.Price = &trade.Price{Amount: ask, Currency: "exalted"}
					v.Listing.Account.Name = "seller " + id
					if bases == 2 {
						v.Gone = id == "a" || mode == "gone"
						if id == "b" {
							v.Listing.Price.Amount = 20
						}
					}
					rows = append(rows, v)
				}
				writeSplinterheart(w, rows)
			}))
			defer srv.Close()
			clock := &presetClock{at: time.Now()}
			lim := trade.NewLimiter("", clock)
			client := trade.NewClient(srv.Client(), "test", "", lim)
			client.BaseURL = srv.URL
			m := MarketReview{}
			m.forges[0] = forgeQuote{ore: 7, crest: 1, start: .02, end: .90}
			local := Local{League: "Example", Rates: price.Rates{ExaltedPerDivine: 100}, Automatic: true, Markets: &m,
				recipePlan: []Criteria{r.item(false), r.item(true)}}
			local.Reading = func(n int, _ context.CancelFunc) {
				if n != 2*batch || mode == "fast" {
					return
				}
				clock.at = clock.at.Add(time.Minute)
				if mode == "cooldown" {
					ticket, err := lim.Acquire(t.Context(), trade.PolicyFetch)
					if err != nil {
						t.Fatal(err)
					}
					lim.Observe(ticket, http.Header{"Retry-After": {"600"}}, 429)
				}
			}
			local.fetchPresets(t.Context(), liveMarket{client: client}, 0)
			wantBases, wantDeals := 2, batch
			switch mode {
			case "fast", "cooldown":
				wantBases = 1
			case "changed":
				wantDeals = 3
			case "gone":
				wantDeals = 0
			}
			if searches != 2 || upgrades != 1 || bases != wantBases || (local.Coverage.Problem != "") != (mode == "error") {
				t.Fatal(searches, upgrades, bases, local.Coverage)
			}
			f := Default()
			f.MinProfit, f.MinROI, f.Budget = 0, 0, .12
			finder := Finder{Now: time.Now(), League: local.League, Source: local, Rates: local.Rates}
			report, err := finder.Scan(t.Context(), f)
			deals := report.Ranked(price.Amount{Value: 12, Unit: price.UnitExalted})
			if err != nil || len(deals) != wantDeals {
				t.Fatal(err, len(deals), wantDeals)
			}
			for _, d := range deals {
				if len(d.Buy) != 1 || (mode == "changed" && !slices.Contains([]string{"c", "d", "e"}, d.Buy[0].ID)) {
					t.Fatal("unavailable or repriced listing", d)
				}
			}
		})
	}
}

func TestAutomaticRecipeEvidence(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	f := Default()
	f.MinProfit, f.MinROI, f.Budget = 0, 0, .12
	r := forgeRecipes[0]
	for _, tc := range []struct {
		name          string
		start, finish float64
		supply        string
		want          int
	}{
		{"check both", 4, 70, "", 1},
		{"base exceeds budget with materials", 5, 70, "", 0},
		{"competing price", 4, 20, "", 0},
		{"sold out", 0, 70, "empty", 0},
		{"one seller and old cached stock", 4, 70, "one", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var order []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					var q trade.SearchRequest
					if e := json.NewDecoder(req.Body).Decode(&q); e != nil {
						t.Error(e)
					}
					if q.Query.Name == "" {
						order = append(order, "other")
						fmt.Fprint(w, `{"total":0,"result":[]}`)
						return
					}
					if q.Query.Filters[trade.GroupTrade] != nil || q.Query.Filters[trade.GroupMisc] == nil || q.Query.Filters[trade.GroupMisc].Filters["sanctified"].Option != "false" {
						t.Error("wrong recipe filters")
					}
					order = append(order, q.Query.Type)
					if tc.supply == "empty" {
						fmt.Fprint(w, `{"total":0,"result":[]}`)
						return
					}
					key := "b"
					if q.Query.Type == r.Upgrade {
						key = "u"
					}
					var ids []string
					for i := range 17 {
						ids = append(ids, fmt.Sprintf("%s%d", key, i))
					}
					json.NewEncoder(w).Encode(trade.SearchResponse{ID: key, Total: 17, Result: ids})
					return
				}
				var replies []trade.FetchResult
				for _, id := range strings.Split(strings.TrimPrefix(req.URL.Path, "/api/trade2/fetch/"), ",") {
					base, ask := r.Base, tc.start
					if strings.HasPrefix(id, "u") {
						base, ask = r.Upgrade, tc.finish
					}
					v := trade.FetchResult{ID: id, Item: trade.ItemDetails{Name: r.Name, Rarity: "Unique", BaseType: base, TypeLine: base, ItemLevel: 80}}
					v.Listing.Price = &trade.Price{Amount: ask, Currency: "exalted"}
					v.Listing.Account.Name = "seller " + id
					if tc.supply == "one" && base == r.Base {
						v.Listing.Account.Name = "one seller"
					}
					replies = append(replies, v)
				}
				writeSplinterheart(w, replies)
			}))
			defer srv.Close()
			m := MarketReview{}
			m.forges[0] = forgeQuote{ore: 7, crest: 1, start: .02, end: .90}
			helm := f
			helm.Class = "Helmets"
			local := Local{League: "Example", Rates: rates, Automatic: true, Markets: &m, Presets: []Strategy{{"A", helm}}}
			preview := local.withRecipes(nil, rates, f)
			if len(preview.Leads) != 1 || preview.bestRecipe(1) != nil {
				t.Fatal(preview)
			}
			local.recipePlan = preview.bestRecipe(2)
			client := trade.NewClient(srv.Client(), "test", "", nil)
			client.BaseURL = srv.URL
			local.fetchPresets(t.Context(), liveMarket{client: client}, 0)
			want := []string{r.Base, r.Upgrade, "other"}
			if tc.supply == "empty" {
				want = []string{r.Base, "other"}
			}
			if !slices.Equal(order, want) || (tc.supply != "empty" && len(local.Market) != 20) {
				t.Fatal(order, len(local.Market))
			}
			for _, o := range local.Market {
				if !o.EvidenceOnly {
					t.Fatal("price check became a purchase")
				}
			}
			if tc.supply == "one" {
				for i := range 3 {
					old := local.Market[0]
					old.Listing.ID = fmt.Sprintf("cached%d", i)
					old.Listing.Seller = old.Listing.ID
					old.Seen = old.Seen.Add(-time.Minute)
					local.Market = append(local.Market, old)
				}
			}
			finder := Finder{Now: time.Now(), League: local.League, Source: local, Rates: rates}
			report, err := finder.Scan(t.Context(), f)
			if err != nil || len(report.Markets.Leads) != tc.want || report.Checked != 0 {
				t.Fatal(err, report.Markets, report.Checked)
			}
			if tc.want > 0 {
				deals := report.Ranked(price.Amount{Value: 12, Unit: price.UnitExalted})
				if len(deals) != 10 {
					t.Fatal("missing individual bases", len(deals))
				}
				for _, d := range deals {
					if len(d.Buy) != 1 || d.Buy[0].Item.BaseType != r.Base || !strings.HasPrefix(d.Buy[0].ID, "b") || math.Abs(d.Gain-.23) > 1e-8 {
						t.Fatal(d)
					}
				}
				v := report.Markets.Leads[0]
				if !v.CheckedAsks || math.Abs(v.Profit-.23) > 1e-8 || math.Abs(v.Cost-.12) > 1e-8 || math.Abs(v.Proceeds-.35) > 1e-8 {
					t.Fatal(v)
				}
			}
			if preview.Leads[0].CheckedAsks || preview.Leads[0].Forge.Start != .02 {
				t.Fatal("preview was overwritten")
			}
		})
	}
}

func TestAutomaticRecipeCooldown(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls++
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	client := trade.NewClient(srv.Client(), "test", "", trade.NewLimiter("", nil))
	client.BaseURL = srv.URL
	m := MarketReview{Leads: []MarketLead{
		{Sell: "Exchange", Profit: 100},
		{Rings: &RingPrices{}, Profit: 10},
		{Forge: &ForgePrices{ForgeRecipe: forgeRecipes[0]}, Profit: 5},
	}}
	if len(m.bestRecipe(4)) != 4 || len(m.bestRecipe(3)) != 2 || m.bestRecipe(1) != nil {
		t.Fatal("recipe check did not respect remaining search allowance")
	}
	f := Default()
	f.MinProfit, f.MinROI = 0, 0
	local := Local{League: "Example", Markets: &MarketReview{}, Presets: AllPresets(f, nil), recipePlan: m.bestRecipe(4), ringIndex: [4]float64{1, 1, 1, 5}}
	local.fetchPresets(t.Context(), liveMarket{client: client}, 0)
	if calls != 1 || !local.Coverage.Incomplete() || len(local.recipeIDs) != 0 {
		t.Fatal(calls, local.Coverage, local.recipeIDs)
	}
	result := local.withRecipes(nil, price.Rates{}, f)
	if len(result.Leads) != 1 || result.Leads[0].CheckedAsks {
		t.Fatal("a cooldown is neither a verified search nor a sold-out item", result)
	}
}

func TestAutomaticLots(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	var hours []exchangeHour
	for range exchangeHours {
		hours = append(hours, exchangeHour{
			chaosID: {exalted: exchangeVolume{100, 1000}},
			currencyPath + "OmenOnLowLifeRecoverCharges": {exalted: exchangeVolume{100, 100}, chaos: exchangeVolume{100, 30}},
			jewellerID: {exalted: exchangeVolume{20, 100}},
			currencyPath + "CurrencyUpgradeMagicToRare": {jewellers: exchangeVolume{300, 30}, exalted: exchangeVolume{300, 600}},
		})
	}
	check := func(budget float64, fit bool) []MarketLead {
		return reviewExchange(hours, time.Now(), rates, exchangeLimits{filters: Filters{Budget: budget}, fitLots: fit}).Leads
	}
	if len(check(.09, false)) != 0 || len(check(.03, true)) != 0 {
		t.Fatal("manual sizes changed or incomplete orders accepted")
	}
	// 7, 8 and 9 units each fetch two chaos. Spending 7 earns the most.
	v := check(.09, true)
	if len(v) != 2 || v[0].Inputs != 7 || v[0].PayExalted != 7 || v[0].ReceiveChaos != 2 || v[1].Inputs != 1 || v[1].PayExalted != 5 || v[1].Outputs != 10 || v[1].ReceiveExalted != 20 {
		t.Fatal(v)
	}
	if v = check(10, true); len(v) != 2 || v[0].Inputs != 10 || v[1].Inputs != 3 {
		t.Fatal("scaled beyond supported lot, or bought more than necessary", v)
	}
	delete(hours[0], jewellerID)
	if v = check(.09, true); len(v) != 1 || v[0].ReceiveExalted != 0 {
		t.Fatal("skipped volume check", v)
	}
}
