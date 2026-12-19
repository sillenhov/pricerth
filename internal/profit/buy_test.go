package profit

import (
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestBuyURLTargetsOriginalListing(t *testing.T) {
	l := price.Listing{ID: "private-id", Seller: "private-seller", Amount: 3, Currency: "chaos", Divine: .12,
		Item: &price.ItemSummary{Class: "Body Armours", Rarity: "Rare", Name: "Dusk Hide", BaseType: "Assassin Garb", ItemLevel: 80, Quality: 18, Sockets: 2,
			Mods: []price.ItemMod{{StatID: "explicit.stat_123|5", Value: 1}, {StatID: "explicit.stat_555", Value: 46}}}}
	check := func() trade.Query {
		t.Helper()
		link := BuyURL("League 2", l)
		u, e := url.Parse(link)
		if e != nil || u.Scheme != "https" || u.Host != "www.pathofexile.com" || u.Path != "/trade2/search/poe2/League 2" || strings.Contains(link, "private") {
			t.Fatal(link)
		}
		var r trade.SearchRequest
		if err := json.Unmarshal([]byte(u.Query().Get("q")), &r); err != nil {
			t.Fatal(err)
		}
		q := r.Query
		if q.Status == nil || q.Status.Option != trade.StatusSecurable || q.Type != l.Item.BaseType {
			t.Fatal(q)
		}
		p := q.Filters[trade.GroupTrade].Filters["price"]
		if p.Option != "chaos" || p.Min == nil || p.Max == nil || *p.Min != 3 || *p.Max != 3 {
			t.Fatal("wrong currency or ask", p)
		}
		return q
	}
	q := check()
	if q.Name != "" || *q.Filters[trade.GroupType].Filters["ilvl"].Max != 80 || *q.Filters[trade.GroupType].Filters["quality"].Min != 18 || *q.Filters[trade.GroupEquipment].Filters["total_augment_sockets"].Max != 2 ||
		len(q.Stats) != 0 {
		t.Fatal(q)
	}
	l.Item = &price.ItemSummary{Class: "Rings", BaseType: "Two-Stone Ring", Rarity: "Unique", Name: "Berek's Pass"}
	if q = check(); q.Name != l.Item.Name || q.Filters[trade.GroupMisc].Filters["sanctified"].Option != "false" {
		t.Fatal(q)
	}
	l.Item = &price.ItemSummary{Class: "Skill Gems", BaseType: "Spark", GemLevel: 19, Sockets: 4, Corrupted: true}
	q = check()
	g := q.Filters[trade.GroupMisc].Filters
	if *g["gem_level"].Min != 19 || *g["gem_sockets"].Max != 4 || g["corrupted"].Option != "true" {
		t.Fatal(g)
	}
	l.Item = &price.ItemSummary{Class: "Stackable Currency", BaseType: "Rune"}
	l.Stack = 13
	if g = check().Filters[trade.GroupMisc].Filters; *g["stack_size"].Min != 13 {
		t.Fatal(g)
	}
	l.Amount = math.NaN()
	if BuyURL("League", l) != "" {
		t.Fatal("invalid ask")
	}
}

func TestBuyURLDoesNotOverfilterRampartRaptor(t *testing.T) {
	l := price.Listing{ID: "private-id", Currency: "exalted", Amount: 1,
		Item: &price.ItemSummary{Class: "Crossbows", BaseType: "Tense Crossbow", Rarity: "Unique", Name: "Rampart Raptor",
			ItemLevel: 53, Mods: []price.ItemMod{{StatID: "explicit.stat_123", Value: 52}, {StatID: "explicit.stat_456", Value: 39}}}}
	link := BuyURL("League 2", l)
	if link == "" || strings.Contains(link, "quality") || strings.Contains(link, "augment_sockets") || strings.Contains(link, "explicit.stat") {
		t.Fatal(link)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	var req trade.SearchRequest
	if err := json.Unmarshal([]byte(u.Query().Get("q")), &req); err != nil {
		t.Fatal(err)
	}
	q := req.Query
	ask := q.Filters[trade.GroupTrade].Filters["price"]
	level := q.Filters[trade.GroupType].Filters["ilvl"]
	if q.Name != "Rampart Raptor" || q.Type != "Tense Crossbow" || ask.Option != "exalted" ||
		*ask.Min != 1 || *ask.Max != 1 || *level.Min != 53 || *level.Max != 53 {
		t.Fatal(q)
	}
}

func TestRankedBuyoutsByProfit(t *testing.T) {
	r := Report{Rates: price.Rates{ExaltedPerDivine: 100}}
	makeChoice := func(origin, id string, gain, extra float64) Choice {
		return Choice{Group: Recommended, Offer: Offer{Origin: origin, Listing: price.Listing{ID: id, Seller: "seller", Amount: 5, Currency: "exalted", Divine: .05, Item: &price.ItemSummary{BaseType: "Helmet"}}},
			Quote: Quote{Known: true, Complete: true, Conservative: gain, MaxCost: extra}}
	}
	r.Results = []Choice{makeChoice("Trade", "a", .13, .05), makeChoice("Cache", "b", .2, .03), makeChoice("Price check", "c", .13, .04), makeChoice("Trade", "a", .05, 0),
		makeChoice("Trade", "expensive", 999, .051), makeChoice("Exchange", "lot", .15, 0), makeChoice("Import", "manual", .16, 0), makeChoice("Trade", "", .17, 0)}
	deals := r.Ranked(price.Amount{Value: 10, Unit: price.UnitExalted})
	var ids []string
	for _, d := range deals {
		for _, b := range d.Buy {
			ids = append(ids, b.ID)
		}
	}
	if len(deals) != 6 || strings.Join(ids, ",") != "b,c,a" {
		t.Fatal(deals, ids)
	}
}

func TestRecipeBuyoutsUseEligibleStock(t *testing.T) {
	r := Report{Rates: price.Rates{ExaltedPerDivine: 100}}
	f := &ForgePrices{ForgeRecipe: forgeRecipes[0], index: .60, Start: .05, Ore: .03, Crest: .01}
	g := &RingPrices{Prices: [4]float64{.02, .04, .03, .5}}
	r.Markets.Leads = []MarketLead{{Buy: f.Name, Forge: f, Cost: .09, Proceeds: .30, Profit: .21, CheckedAsks: true},
		{Buy: "Rings", Rings: g, Cost: .09, Proceeds: .45, Profit: .36, CheckedAsks: true}}
	add := func(c Criteria, id string, cost float64) {
		item := &price.ItemSummary{Name: c.Name, BaseType: c.Base, Class: c.Class, Rarity: "Unique", ItemLevel: 75}
		if c.Name == f.Name {
			item.Mods = []price.ItemMod{
				{Domain: "explicit", Text: "140% increased Physical Damage", Value: 140},
				{Domain: "explicit", Text: "+60 to Accuracy Rating", Value: 60},
				{Domain: "explicit", Text: "25% increased Projectile Speed", Value: 25},
			}
		}
		r.recipeStock = append(r.recipeStock, price.Listing{ID: id, Seller: id, Divine: cost, Item: item})
	}
	add(f.item(false), "cheap", .02)
	add(f.item(false), "next", .04)
	add(f.item(false), "over", .06)
	add(f.item(true), "upgrade1", .60)
	add(f.item(true), "upgrade2", .61)
	add(f.item(true), "upgrade3", .62)
	add(taming[0], "grip", .02)
	add(taming[1], "pass", .03)
	add(taming[2], "respite", .01)
	add(taming[0], "lower", .01)
	b := price.Amount{Value: 10, Unit: price.UnitExalted}
	deals := r.Ranked(b)
	if len(deals) != 3 || len(deals[0].Buy) != 3 || deals[0].Buy[0].ID != "lower" || math.Abs(deals[0].Gain-.4) > 1e-8 ||
		deals[1].Buy[0].ID != "cheap" || math.Abs(deals[1].Gain-.24) > 1e-8 || deals[2].Buy[0].ID != "next" || f.Start != .05 || g.Prices[0] != .02 {
		t.Fatal(deals)
	}
	r.recipeStock = r.recipeStock[:6]
	r.Markets.Leads[0].CheckedAsks = false
	for _, d := range r.Ranked(b) {
		if len(d.Buy) != 0 {
			t.Fatal("partial stock became a travel action", d)
		}
	}
}
