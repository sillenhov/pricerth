package profit

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/price"
	"pricerth/internal/trade"
)

func TestCategoryNarrowsLivePresets(t *testing.T) {
	f := Default()
	f.Criteria = Criteria{Class: "Armour", Level: 70}
	f.Others = []Criteria{{Class: "Rings"}}
	saved := Default()
	saved.Criteria = Criteria{Class: "Boots", Base: "Expert Boots", Rarity: "Rare"}
	saved.MaxBuy = 1
	unrelated := Default()
	unrelated.Criteria = Criteria{Class: "Bows"}
	unrelated.MaxBuy, unrelated.Units.MaxBuy = 20, price.UnitChaos
	b := PresetBatch{Saved: []Strategy{{"Mine", saved}, {"Unrelated", unrelated}}}
	f.Category = "Boots"
	got, err := b.resolve(f, price.Rates{})
	if err != nil || len(got) < 4 {
		t.Fatal(err, got)
	}
	var shortlist, mine, unique bool
	for _, s := range got {
		v := s.Filters
		if v.Class != "Boots" {
			t.Fatal(s)
		}
		q := marketRequest(v, nil).Query
		if q.Filters[trade.GroupType].Filters["category"].Option != "armour.boots" {
			t.Fatal(q)
		}
		shortlist = shortlist || v.Level == 70
		mine = mine || s.Name == "Mine" && v.MaxBuy == 1 && v.Base == "Expert Boots"
		unique = unique || v.Rarity == "Unique"
	}
	if !shortlist || !mine || !unique || b.Saved[0].Filters.Class != "Boots" || f.Class != "Armour" {
		t.Fatal(got)
	}
	f.Category = "Armour"
	all, err := b.resolve(f, price.Rates{})
	if err != nil || !slices.ContainsFunc(all, func(s Strategy) bool { return s.Filters.Class == "Body Armours" }) {
		t.Fatal(err, all)
	}
	for _, s := range all {
		if !f.Category.includes(s.Filters.Class) {
			t.Fatal(s)
		}
	}
}

func TestCategoryCoverage(t *testing.T) {
	f := Default()
	for _, class := range gamedata.TradeClasses() {
		f.Category = Category(class)
		list, err := (PresetBatch{}).resolve(f, price.Rates{})
		if err != nil || len(list) == 0 {
			t.Fatal(class, err)
		}
		for _, s := range list {
			if strings.HasPrefix(class, "Uncut ") && marketRequest(s.Filters, nil).Query.Type != strings.TrimSuffix(class, "s") {
				t.Fatal("unscoped gem search", s)
			}
			if !f.Category.includes(s.Filters.Class) {
				t.Fatal(class, s)
			}
		}
	}
	f.Category = Uniques
	list, err := (PresetBatch{}).resolve(f, price.Rates{})
	if err != nil || len(list) == 0 {
		t.Fatal(err)
	}
	for _, s := range list {
		if s.Filters.Rarity != "Unique" {
			t.Fatal(s)
		}
	}
	f.Category = "Unknown"
	if _, err := (PresetBatch{}).resolve(f, price.Rates{}); err == nil {
		t.Fatal("invalid category broadened the search")
	}
}

func TestCategorySeparatesMarketRoutes(t *testing.T) {
	rates := price.Rates{ExaltedPerDivine: 100, ChaosPerDivine: 10}
	for _, tc := range []struct {
		cat                  Category
		exchange, ore, rings bool
	}{
		{"", true, true, true}, {Exchange, true, false, false}, {Recipes, false, true, true}, {Uniques, false, true, true},
		{"Accessories", false, false, true}, {"Rings", false, false, true}, {"Helmets", false, false, false},
		{"Armour", false, true, false}, {"Bows", false, true, false}, {"Stackable Currency", true, false, false},
		{"Runes", false, false, false}, {"Gems", false, false, false},
	} {
		f := Filters{Category: tc.cat}
		m := reviewExchange(bodyHistory(), time.Now(), rates, exchangeLimits{filters: f})
		if (len(m.Leads) > 0) != tc.exchange || tc.cat.forge(AllTypes) != tc.ore || tc.cat.recipe("Rings") != tc.rings {
			t.Fatal(tc, m)
		}
	}
	if !Category("Gems").exchangeItem(gemPath+"SupportGemA") || !Category("Runes").exchangeItem(runePath+"RuneA") || Category("Runes").exchangeItem(runePath+"TalismanBear") || Category("Boots").needsExchange() {
		t.Fatal("misclassified exchange route")
	}
}

func TestCategoryMarketOnlySkipsGear(t *testing.T) {
	now := time.Now()
	gear := Offer{Listing: price.Listing{Item: &price.ItemSummary{Class: "Boots", BaseType: "Boots", Rarity: "Rare"}, ID: "a", Seller: "test", Divine: 1}, Seen: now}
	for _, cat := range []Category{Exchange, Recipes} {
		f := Default()
		f.Category = cat
		list, err := (PresetBatch{}).resolve(f, price.Rates{})
		if err != nil || len(list) != 0 {
			t.Fatal(cat, err, list)
		}
		finder := Finder{League: "Test", Now: now, Source: Snapshot{gear}}
		s, err := finder.Begin(context.Background(), f)
		if err != nil || len(s.queue) != 0 || s.Report.Offered != 0 {
			t.Fatal(cat, err, s.Report)
		}
	}
}

func TestCategoryScopesRecentListingsAndRecipePreview(t *testing.T) {
	now := time.Now()
	f := Default()
	f.Category = "Body Armours"
	f.MinProfit, f.MinROI = 0, 0
	presets, err := (PresetBatch{}).resolve(f, price.Rates{})
	if err != nil {
		t.Fatal(err)
	}
	m := MarketReview{}
	m.forges[0] = forgeQuote{ore: 7, crest: 1, start: .02, end: .90} // Bow
	m.forges[1] = forgeQuote{ore: 7, crest: 1, start: .02, end: .90} // Body armour
	l := Local{Now: now, League: "Example", Dir: t.TempDir(), Rates: price.Rates{ExaltedPerDivine: 100}, Markets: &m, Presets: presets}
	for i, class := range []string{"Body Armours", "Bows", "Rings"} {
		l.Market = append(l.Market, Offer{Listing: price.Listing{Item: &price.ItemSummary{Class: class, Rarity: "Unique", Name: class, BaseType: class}, ID: class, Seller: class, Divine: .1}, Seen: now.Add(-time.Duration(i) * time.Minute)})
	}
	preview := l.withRecipes(nil, l.Rates, f)
	if len(preview.Leads) != 1 || preview.Leads[0].Forge.Class != "Body Armours" {
		t.Fatal(preview.Leads)
	}
	search, err := (Finder{Source: l, League: l.League, Rates: l.Rates, Now: now}).Begin(t.Context(), f)
	if err != nil || len(search.queue) != 1 || search.queue[0].Listing.ID != "Body Armours" || len(search.Report.Markets.Leads) != 1 || !search.Report.Expires.Equal(now.Add(price.ResultTTL)) {
		t.Fatal(err, len(search.queue), search.Report.Expires, search.Report.Markets.Leads)
	}
}
