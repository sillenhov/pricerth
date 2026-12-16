package price

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

func TestListedItemPricedFromPeers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ask   float64
		age   time.Duration
		stuck bool
	}{
		{"lower than peers", 3, 48 * time.Hour, false},
		{"half for twelve hours", 2.5, 12 * time.Hour, true},
		{"new", 1, 12*time.Hour - time.Second, false},
		{"old bargain", 1, 48 * time.Hour, true},
		{"above peers", 9, 48 * time.Hour, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
			item.Note = &parser.PriceNote{Kind: "~b/o", Amount: tc.ask, Currency: "div"}
			ls := newLadderSetup(t, nil)
			ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
			own, peer := ladderListed("dmg", "spell", "fire"), ladderListed("dmg", "spell", "fire")
			own["name"] = item.Name
			one := listed(1, div(tc.ask), own)
			one.ids = []string{"self"}
			one.indexed = []time.Time{ls.clock.Now().Add(-tc.age)}
			a := join(one, listed(2, div(5), peer), listed(2, div(6), peer), listed(2, div(7), peer), listed(2, div(8), peer))
			a.ids, a.indexed = one.ids, one.indexed
			ls.answers = map[string]searchAnswer{exactKey: a, nearKey: one}
			res, src, updates := ls.run(t, context.Background(), item, m)
			if res.Headline != (Amount{5, UnitDivine}) || res.Like != 8 || res.Listings != 8 || len(res.Compared) != 8 || len(src.Entries) != 8 || src.Total != 8 {
				t.Fatalf("got %v from %d like, %d listings, %d compared, %d entries, %d total", res.Headline, res.Like, res.Listings, len(res.Compared), len(src.Entries), src.Total)
			}
			if l := res.OwnListing; l == nil || l.ID != "self" || l.Status != ListingOwn || l.Amount != tc.ask || l.Divine != tc.ask || l.Stuck != tc.stuck || len(res.Cautions) != 0 {
				t.Fatalf("own %+v, cautions %q", l, res.Cautions)
			}
			conf := ConfidenceHigh
			if tc.stuck {
				conf = ConfidenceLow
			}
			if res.Confidence != conf || src.Confidence != conf {
				t.Fatalf("confidence %q / %q want %q", res.Confidence, src.Confidence, conf)
			}
			for _, u := range updates {
				if u.Source.Source != SourceTrade || u.Source.Estimate.IsZero() {
					continue
				}
				if u.Source.Estimate != res.Headline || u.Source.Confidence != conf || slices.ContainsFunc(u.Source.Entries, func(l Listing) bool { return l.ID == "self" }) {
					t.Errorf("wrong update %v %q", u.Source.Estimate, u.Source.Confidence)
				}
			}
			deps := ls.api.deps(t, ls.dir)
			deps.Stats, deps.Clock = m, ls.clock
			v, err := NewRevaluer(context.Background(), res, ls.opts, deps)
			if err != nil {
				t.Fatal(err)
			}
			if _, n, _, _, v0 := v.Model(); n != 8 || math.Abs(v0-5) > 1e-8 {
				t.Errorf("craft model %d, %g", n, v0)
			}
			// A check without a note reuses the unfiltered cached searches.
			item.Note = nil
			plain, _, _ := ls.run(t, context.Background(), item, m)
			if plain.OwnListing != nil || len(plain.Compared) != 9 || (tc.ask == 3 && plain.Headline.Value != 3) {
				t.Fatalf("cache polluted: %v, %d compared", plain.Headline, len(plain.Compared))
			}
		})
	}
}

func TestListedItemAlone(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	item.Note = &parser.PriceNote{Kind: "~price", Amount: 3, Currency: "divine"}
	one := ladderListed("dmg", "spell", "fire")
	one["name"] = item.Name
	a := listed(1, div(3), one)
	a.ids = []string{"self"}
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: a, nearKey: a})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if !res.Headline.IsZero() || res.OwnListing == nil || s.Total != 0 || len(s.Entries) > 0 || len(res.Compared) > 0 || len(ls.queries()) < 2 {
		t.Fatalf("own-only price=%v total=%d attempts=%d", res.Headline, s.Total, len(ls.queries()))
	}
	ls.opts.ExcludeItems = []string{"self"}
	res, _, _ = ls.run(t, context.Background(), item, m)
	if !res.Headline.IsZero() || res.OwnListing != nil {
		t.Fatal("manual exclusion did not take precedence")
	}
}

func TestOwnListingOnWiden(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		c.item.Note = &parser.PriceNote{Kind: "~b/o", Amount: 1, Currency: "divine"}
		one := ladderListed(c.all...)
		one["name"] = c.item.Name
		a := listed(1, div(1), one)
		a.ids = []string{"self"}
		return map[string]searchAnswer{c.exact: listed(4, div(4), ladderListed(c.all...)), c.w1: a, c.w2: a}
	})
	v := c.revaluer(t)
	if added, _, err := v.Widen(context.Background(), nil); err != nil || added != 0 || len(c.widened()) == 0 {
		t.Fatalf("widen added %d, err=%v, tried %d", added, err, len(c.widened()))
	}
}

func TestOwnListingIdentityAndSingleExclusion(t *testing.T) {
	it, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	it.Note = &parser.PriceNote{Kind: "~price", Amount: 1.5, Currency: "ex"}
	r := &runner{item: it, mine: mineSummaryWith(it, m, nil)}
	l := listing{ID: "self", Amount: 1.5, Currency: "exalted", Item: r.mine}
	if !r.matchesCheckedItem(l) {
		t.Fatal("did not match the copied item")
	}
	for name, change := range map[string]func(*listing){
		"id":         func(l *listing) { l.ID = "" },
		"price":      func(l *listing) { l.Amount = 1.6 },
		"currency":   func(l *listing) { l.Currency = "chaos" },
		"name":       func(l *listing) { l.Item.Name = "Another Crown" },
		"base":       func(l *listing) { l.Item.BaseType = "Other Base" },
		"ilvl":       func(l *listing) { l.Item.ItemLevel-- },
		"corruption": func(l *listing) { l.Item.Corrupted = true },
		"sockets":    func(l *listing) { l.Item.Sockets++ },
		"stack":      func(l *listing) { l.Stack = 2 },
		"no details": func(l *listing) { l.Item = nil },
	} {
		candidate, summary := l, *r.mine
		candidate.Item = &summary
		change(&candidate)
		if r.matchesCheckedItem(candidate) {
			t.Errorf("%s mismatch accepted", name)
		}
	}
	also := l
	also.ID = "peer"
	if left := r.excludeListings([]listing{l, also}); len(left) != 1 || left[0].ID != "peer" {
		t.Fatal("excluded more than one id")
	}
	if left := r.excludeListings([]listing{also, l}); len(left) != 1 || left[0].ID != "peer" {
		t.Fatal("selection changed with order")
	}
}

func TestListedUniqueRequiresRolls(t *testing.T) {
	item := &parser.Item{Class: "Helmets", Name: "Example", Rarity: parser.RarityUnique, BaseType: "Archon Crown", ItemLevel: 82,
		Note: &parser.PriceNote{Kind: "~b/o", Amount: 1, Currency: "divine"}, Mods: []parser.Mod{{Text: "+20 to maximum Life"}, {Text: "+30 to maximum Mana"}}}
	r := &runner{item: item, mine: mineSummaryWith(item, nil, nil)}
	l := listing{ID: "self", Amount: 1, Currency: "divine", Item: mineSummaryWith(item, nil, nil)}
	slices.Reverse(l.Item.Mods)
	if !r.matchesCheckedItem(l) {
		t.Fatal("identical rolls in another order")
	}
	l.Item.Mods[1].Text = "+19 to maximum Life"
	if r.matchesCheckedItem(l) {
		t.Fatal("excluded a different roll of the same unique")
	}
}

func TestOwnListingBeforeSellerFilter(t *testing.T) {
	// A normal item with no stat profile gets the asking-price estimate.
	item := &parser.Item{Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Sapphire Ring", ItemLevel: 12,
		Note: &parser.PriceNote{Kind: "~price", Amount: 1, Currency: "divine"}}
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(4)}
	api.sellers = []string{"a", "a"}
	api.items = []map[string]any{{"baseType": "Sapphire Ring", "ilvl": 12, "rarity": "Normal"}, {"baseType": "Sapphire Ring", "ilvl": 13, "rarity": "Normal"}}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.Headline.Value != 4 || res.Listings != 1 || res.OwnListing == nil || len(res.Sources[0].Entries) != 1 || res.Sources[0].Entries[0].Status != ListingUsed {
		t.Fatalf("same seller's other listing lost: %v from %d, basis %s", res.Headline, res.Listings, res.Basis)
	}
}

func TestListedMagicFullName(t *testing.T) {
	item := &parser.Item{Class: "Rings", BaseType: "Sapphire Ring of the Fox", Rarity: parser.RarityMagic, ItemLevel: 82,
		Note: &parser.PriceNote{Kind: "~price", Amount: 1, Currency: "divine"}, Mods: []parser.Mod{{Text: "+10 to Dexterity"}}}
	r := &runner{item: item, mine: mineSummaryWith(item, nil, nil)}
	l := listing{ID: "self", Amount: 1, Currency: "divine", Item: mineSummaryWith(item, nil, nil), MagicName: item.BaseType}
	l.Item.BaseType = "Sapphire Ring"
	if !r.matchesCheckedItem(l) {
		t.Fatal("magic name and rolls match")
	}
	l.MagicName = "Ruby Ring of the Fox"
	if r.matchesCheckedItem(l) {
		t.Fatal("unrelated base")
	}
}

func TestListedRareWithoutComparison(t *testing.T) {
	item := &parser.Item{Class: "Waystones", BaseType: "Waystone (Tier 10)", WaystoneTier: 10, Name: "Silent Path", Rarity: parser.RarityRare, ItemLevel: 75,
		Note: &parser.PriceNote{Kind: "~price", Amount: 1, Currency: "exalted"}}
	r := &runner{item: item}
	l := listing{ID: "self", Amount: 1, Currency: "exalted", Item: mineSummaryWith(item, nil, nil)}
	if !r.matchesCheckedItem(l) || r.mine != nil {
		t.Fatal("match must leave the tier-based estimate unchanged")
	}
}

func TestOwnListingSplitTabletImplicit(t *testing.T) {
	// A plain copy can tag just the second line of a two-line implicit.
	it, err := parser.Parse("Item Class: Tablet\nRarity: Unique\nMastered Domain\nIrradiated Tablet\n--------\nItem Level: 74\n--------\nAdds Irradiated to a Map \n1 use remaining (implicit)\n--------\nMap also counts as a Swamp Map\n--------\nNote: ~b/o 1 chaos\n")
	if err != nil {
		t.Fatal(err)
	}
	r := &runner{item: it, mine: mineSummaryWith(it, nil, nil)}
	other := *r.mine
	other.Mods = []ItemMod{{Text: "Adds Irradiated to a Map \n1 use remaining"}, {Text: "Map also counts as a Swamp Map"}}
	l := listing{ID: "self", Amount: 1, Currency: "chaos", Item: &other}
	if !r.matchesCheckedItem(l) {
		t.Fatalf("missed matching tablet with %d clipboard modifiers", len(r.mine.Mods))
	}
	other.Mods[1].Text = "Map also counts as a Grass Map"
	if r.matchesCheckedItem(l) {
		t.Fatal("excluded another variant of Mastered Domain")
	}
}
