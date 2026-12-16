package price

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// parseFixture parses a whole item copy from testdata/items.
func parseFixture(t *testing.T, name string) *parser.Item {
	t.Helper()
	item, err := parser.Parse(string(testdataFile(t, filepath.Join("testdata", "items", name))))
	if err != nil || item == nil {
		t.Fatalf("%s: %v", name, err)
	}
	return item
}

// An item whose search does not filter by stats (a waystone) is priced by the asking-price
// estimator of section 5, not compared mod by mod: the live T15 waystone read "over 9.5 exalted"
// with 20 listings at 3 exalted, every one "worse, 0 % match".
func TestRunWaystoneNotCompared(t *testing.T) {
	item := parseFixture(t, "waystone_t15_magic.txt")
	if needsStats(item) {
		t.Fatal("a waystone needs no stats")
	}
	api := newFakeAPI(t)
	for range 20 {
		api.prices = append(api.prices, ex(3))
		api.items = append(api.items, map[string]any{"name": "", "baseType": "Waystone (Tier 15)", "typeLine": "Waystone (Tier 15)",
			"rarity": "Magic", "ilvl": 80, "explicitMods": []any{
				map[string]any{"description": "Monsters deal 30% of Damage as Extra Fire", "domain": "explicit", "hash": "stat.explicit.stat_1"},
			}})
	}
	deps := api.deps(t, t.TempDir())
	// Stat data that knows the waystone's mods (the live check had it).
	deps.Stats = fakeMatcher{
		"Monsters have 93% increased Stun Buildup":                           {ID: "explicit.stat_2", Category: "explicit", Value: 93},
		"Monster have 117% increased Elemental Ailment Application":          {ID: "explicit.stat_3", Category: "explicit", Value: 117},
		"Monsters have 93(90-100)% increased Stun Buildup":                   {ID: "explicit.stat_2", Category: "explicit", Value: 93},
		"Monster have 117(100-119)% increased Elemental Ailment Application": {ID: "explicit.stat_3", Category: "explicit", Value: 117},
	}
	res := Run(context.Background(), item, opts(), deps, nil)
	if res.Headline.Unit != UnitExalted || res.Headline.Value < 2.9 || res.Headline.Value > 3.1 {
		t.Errorf("headline %v, want about 3 exalted", res.Headline)
	}
	if res.Basis == BasisAbove || res.Basis == BasisBelow || len(res.Compared) != 0 || res.Like != 0 || len(res.Drivers) != 0 || res.Mine != nil {
		t.Errorf("basis %q, compared %d, like %d, drivers %d, mine %v", res.Basis, len(res.Compared), res.Like, len(res.Drivers), res.Mine != nil)
	}
	for _, s := range res.Sources {
		for _, e := range s.Entries {
			if e.Cmp != nil || e.Standing != "" || e.Gap != "" {
				t.Fatalf("%s listing compared: %+v", s.Source, e)
			}
		}
	}
	if strings.Contains(res.ConfidenceReason, "as good as yours") {
		t.Errorf("confidence reason %q", res.ConfidenceReason)
	}
	// Section 5's confidence by the listings used: 20 at one price from
	// their own sellers fill the window of 10.
	if res.Listings != EstimateWindow || res.Confidence != ConfidenceHigh {
		t.Errorf("listings %d, confidence %q; want %d, high", res.Listings, res.Confidence, EstimateWindow)
	}

	// A rare through the same fake still gets standings.
	api = newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	api.items = []map[string]any{keyedItem(true), keyedItem(true), keyedItem(true)}
	res = Run(context.Background(), keyedMine(), opts(), api.deps(t, t.TempDir()), nil)
	if len(res.Compared) != 3 || res.Compared[0].Standing == "" || res.Mine == nil {
		t.Errorf("rare: compared %d, %+v", len(res.Compared), res.Compared)
	}
}

// waystoneListing is a listed T15 waystone's item details.
func waystoneListing() map[string]any {
	return map[string]any{"name": "", "baseType": "Waystone (Tier 15)", "typeLine": "Waystone (Tier 15)", "rarity": "Magic", "ilvl": 80,
		"explicitMods": []any{map[string]any{"description": "Monsters deal 30% of Damage as Extra Fire", "domain": "explicit", "hash": "stat.explicit.stat_1"}}}
}

// The live waystone — 19 listings fetched at 3 exalted from 6 sellers of 10,000 found. Each is
// an instant buyout that can be bought at its price, and one seller holds many waystones: a
// seller's further listings count (10 used, high); before, 13 were dropped as duplicates and 3
// of the 6 left were used (medium). A stat-searched item priced by the same section-5 estimator
// (no comparable details) still drops them.
func TestRunSellerListingsCountForGoods(t *testing.T) {
	sellers := []string{"w1", "w1", "w1", "w1", "w2", "w2", "w2", "w2", "w3", "w3", "w3", "w4", "w4", "w4", "w5", "w5", "w5", "w6", "w6"}
	run := func(item *parser.Item, details func() map[string]any) *Result {
		api := newFakeAPI(t)
		api.total, api.sellers = 10000, sellers
		for range sellers {
			api.prices = append(api.prices, ex(3))
			if details != nil {
				api.items = append(api.items, details())
			}
		}
		deps := api.deps(t, t.TempDir())
		deps.Stats = keyedMatcher
		return Run(context.Background(), item, opts(), deps, nil)
	}
	statuses := func(res *Result) map[ListingStatus]int {
		st := map[ListingStatus]int{}
		for _, s := range res.Sources {
			if s.Source == SourceTrade {
				for _, e := range s.Entries {
					st[e.Status]++
				}
			}
		}
		return st
	}
	res := run(parseFixture(t, "waystone_t15_magic.txt"), waystoneListing)
	st := statuses(res)
	if res.Headline.Unit != UnitExalted || math.Abs(res.Headline.Value-3) > 1e-9 || res.Listings != 10 || res.Confidence != ConfidenceHigh ||
		st[ListingDuplicate] != 0 || st[ListingUsed] != 10 {
		t.Errorf("waystone: %v, %d listings, %s, statuses %v; want 3 exalted, 10, high, no duplicate", res.Headline, res.Listings, res.Confidence, st)
	}
	ring := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, Name: "Doom Loop", BaseType: "Gold Ring", ItemLevel: 80,
		Mods: []parser.Mod{
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "19% increased Rarity of Items found", Values: []float64{19}},
			{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance", Values: []float64{35}},
		}}
	res = run(ring, nil) // no item details: nothing to compare, section 5
	st = statuses(res)
	if len(res.Compared) != 0 || res.Listings != 3 || res.Confidence != ConfidenceMedium || st[ListingDuplicate] != 13 || st[ListingUsed] != 3 {
		t.Errorf("rare ring: compared %d, %d listings, %s, statuses %v; want 3, medium, 13 duplicates", len(res.Compared), res.Listings, res.Confidence, st)
	}
	// An unidentified unique needs no stats but is not sold in bulk: one listing per seller
	// still.
	unique := &parser.Item{Class: "Rings", Rarity: parser.RarityUnique, BaseType: "Gold Ring", ItemLevel: 80, Unidentified: true}
	if needsStats(unique) {
		t.Fatal("an unidentified unique needs stats")
	}
	res = run(unique, nil)
	if st = statuses(res); st[ListingDuplicate] != 13 {
		t.Errorf("unidentified unique: %d listings, statuses %v; want 13 duplicates", res.Listings, st)
	}
}

// A quest item is not searched; no source runs.
func TestRunQuestItemNotSearched(t *testing.T) {
	item := parseFixture(t, "quest_origin_spark.txt")
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = stats.Matcher(fakeMatcher{})
	res := Run(context.Background(), item, opts(), deps, nil)
	if n := api.totalCalls(); n != 0 {
		t.Errorf("%d requests", n)
	}
	if !res.Untradeable || !res.Headline.IsZero() || len(res.Sources) != 0 {
		t.Errorf("untradeable %v, headline %v, sources %d", res.Untradeable, res.Headline, len(res.Sources))
	}
	if want := []string{questDiagnostic}; !slices.Equal(res.Diagnostics, want) || len(res.Cautions) != 0 || questDiagnostic != "Quest items cannot be traded." {
		t.Errorf("diagnostics %q, cautions %q", res.Diagnostics, res.Cautions)
	}
	if !IsQuestItem(item) || IsQuestItem(keyedMine()) {
		t.Error("IsQuestItem")
	}
}

// totalCalls is every request the fake answered.
func (f *fakeAPI) totalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}
