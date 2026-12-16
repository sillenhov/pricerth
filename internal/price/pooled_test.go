package price

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// ---- the trade source pools and compares (estimator spec 8.4–8.6) ----

// ladderListed is a listed helmet with the named ladder mods (their texts
// and stat ids), as the trade site's fetch returns it.
func ladderListed(names ...string) map[string]any {
	var mods []any
	for _, n := range names {
		lm := ladderMods[n]
		mods = append(mods, map[string]any{"description": lm.text, "domain": "explicit", "hash": "stat." + lm.id})
	}
	return map[string]any{"name": "N", "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 82, "explicitMods": mods}
}

// listed is k listings at price, each with item.
func listed(k int, p trade.Price, item map[string]any) searchAnswer {
	a := n(k, p)
	for range k {
		a.items = append(a.items, item)
	}
	return a
}

// join is the answers' listings one after the other.
func join(as ...searchAnswer) searchAnswer {
	var out searchAnswer
	for _, a := range as {
		out.prices = append(out.prices, a.prices...)
		for i := range a.prices {
			var item map[string]any
			if i < len(a.items) {
				item = a.items[i]
			}
			out.items = append(out.items, item)
		}
	}
	return out
}

const (
	exactKey   = "T dmg:90 spell:27 fire:27"
	nearKey    = "dmg:80 spell:24 res:24"
	anyBaseKey = "dmg:90 spell:27 res:27"
)

// (a) After a priced exact search the near search runs when it needs no
// wait; both searches' listings are compared and pooled. With a limiter wait
// pending it does not run.
func TestRunPoolsExactAndAnyBase(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	same := ladderListed("dmg", "spell", "fire")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: listed(5, div(3), same), nearKey: listed(3, div(2), same)})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != exactKey+"|"+nearKey {
		t.Fatalf("searches = %q", q)
	}
	if len(res.Compared) != 8 || res.Compared[0].Divine != 2 || res.Compared[7].Divine != 3 {
		t.Fatalf("compared = %+v", res.Compared)
	}
	sets := 0
	for _, l := range res.Compared {
		if l.Cmp == nil || l.Standing != StandingSame || l.Gap != "same stats" || l.Status != ListingUsed {
			t.Errorf("listing %+v", l)
		}
		if l.Sets {
			sets++
			if l.Divine != 2 {
				t.Errorf("sets the price: %+v", l)
			}
		}
	}
	// Eight listings like yours: the 0.40 quantile is 3 div, capped at the
	// 2 div ones.
	if sets != 1 || res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || res.Basis != BasisSimilar || res.Like != 8 ||
		res.Listings != 8 || res.Confidence != ConfidenceHigh || res.ConfidenceReason != "8 listings like yours" {
		t.Errorf("result: headline %v basis %q like %d listings %d %s %q", res.Headline, res.Basis, res.Like, res.Listings,
			res.Confidence, res.ConfidenceReason)
	}
	// No per-search price and no "(used)" beside the pool's number.
	if want := []string{"exact: 5 listings", "near: 3 listings"}; !slices.Equal(s.Tried, want) {
		t.Errorf("tried %q, want %q", s.Tried, want)
	}
	if s.Estimate != res.Headline || len(s.Entries) != 8 || res.League != testLeague || len(res.Cautions) != 0 {
		t.Errorf("source %+v, league %q, cautions %q", s, res.League, res.Cautions)
	}
	if len(res.Drivers) != 4 || res.Drivers[0].Units < res.Drivers[2].Units || res.Drivers[3].Label != "Open slots" {
		t.Errorf("drivers = %+v", res.Drivers)
	}

	// The exact search leaves the limiter restricted: no extra search.
	exact := listed(5, div(3), same)
	exact.restrict = 5
	ls = newLadderSetup(t, map[string]searchAnswer{exactKey: exact, nearKey: listed(3, div(2), same)})
	res, _, _ = ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 1 || ls.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if len(res.Compared) != 5 || res.Headline != (Amount{Value: 3, Unit: UnitDivine}) || len(res.Cautions) != 0 {
		t.Errorf("compared %d, headline %v, cautions %q", len(res.Compared), res.Headline, res.Cautions)
	}
}

// (b) A listing two searches find is pooled once, as first found.
func TestRunPoolsListingOnce(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	same := ladderListed("dmg", "spell", "fire")
	exact := listed(3, div(3), same)
	exact.ids = []string{"A", "B", "C"}
	anyBase := join(listed(1, div(3), same), listed(2, div(2), same))
	anyBase.ids = []string{"A", "D", "E"}
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: exact, nearKey: anyBase})
	res, _, _ := ls.run(t, context.Background(), item, m)
	var ids []string
	for _, l := range res.Compared {
		ids = append(ids, l.ID)
	}
	slices.Sort(ids)
	if strings.Join(ids, " ") != "A B C D E" {
		t.Errorf("pooled ids = %q", ids)
	}
}

// A worse listing compares as worse with its gap; the user's item without
// value units (no mod with a stat) keeps the asking-price estimator.
func TestRunPoolStandings(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: join(
		listed(3, div(3), ladderListed("dmg", "spell", "fire")),
		listed(1, div(1), ladderListed("dmg", "spell")))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if len(res.Compared) != 4 {
		t.Fatalf("compared = %+v", res.Compared)
	}
	if c := res.Compared[0]; c.Standing != StandingClose || c.Gap != "no resistances" {
		t.Errorf("worse listing: %q %q", c.Standing, c.Gap)
	}

	// The user's item without value units (only a trash mod): the listings are compared, but the
	// asking-price estimator prices and its statuses stay.
	item, m = ladderHelmet(t)
	const radius = "20% increased Light Radius"
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 1, Text: radius})
	m[radius] = stats.Match{ID: "explicit.stat_1263695895", Category: "explicit", Value: 20}
	theirs := map[string]any{"name": "N", "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 82, "explicitMods": []any{
		map[string]any{"description": "+40 to Spirit", "domain": "explicit", "hash": "stat.explicit.stat_3981240776"}}}
	ls = newLadderSetup(t, map[string]searchAnswer{"T": join(listed(4, div(2), theirs), listed(1, div(50), theirs))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if res.Basis != BasisAsks || res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || len(res.Compared) != 5 {
		t.Fatalf("basis %q, headline %v, compared %d, searches %q", res.Basis, res.Headline, len(res.Compared), ls.queries())
	}
	want := map[ListingStatus]int{}
	for _, e := range s.Entries {
		want[e.Status]++
	}
	got := map[ListingStatus]int{}
	for _, l := range res.Compared {
		got[l.Status]++
		if l.Cmp == nil || l.Standing != StandingBetter {
			t.Errorf("listing %+v", l)
		}
	}
	if !maps.Equal(got, want) || got[ListingUsed] == 5 {
		t.Errorf("compared statuses %v, the estimator's %v", got, want)
	}
}

// A pooled listing without item details (a result cached before they were kept) is "not
// compared" and in no estimate.
func TestRunPoolNotCompared(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	same := ladderListed("dmg", "spell", "fire")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: join(listed(1, div(1), nil), listed(3, div(3), same), listed(1, div(4), nil))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	statuses := map[ListingStatus]int{}
	for _, l := range res.Compared {
		statuses[l.Status]++
		if (l.Item == nil) != (l.Status == ListingNotCompared) || (l.Item == nil && (l.Cmp != nil || l.Sets)) {
			t.Errorf("listing %+v", l)
		}
	}
	if statuses[ListingNotCompared] != 2 || statuses[ListingUsed] != 3 || res.Headline != (Amount{Value: 3, Unit: UnitDivine}) || res.Listings != 3 {
		t.Errorf("statuses %v, headline %v, listings %d", statuses, res.Headline, res.Listings)
	}
}

// Without weight (every listing far from the user's item) the pool does not price: the
// asking-price estimator, basis asks.
func TestRunPoolWithoutWeight(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:1", "crit:1", "fire:1")
	ls := newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 cast:14 crit:18 fire:27": listed(5, div(3), ladderListed("spirit"))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if res.Basis != BasisAsks || res.Headline != (Amount{Value: 3, Unit: UnitDivine}) || len(res.Compared) != 5 || res.Like != 0 {
		t.Errorf("basis %q, headline %v, compared %d, like %d", res.Basis, res.Headline, len(res.Compared), res.Like)
	}
}

// The stuck caution: shown when the trade source gives the headline, priced in the headline's
// unit, lowering medium to low; the time comes from Deps.Clock.
func TestRunStuckCaution(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC) // far from the real clock
	now := ls.clock.Now()
	a := join(listed(3, div(3), ladderListed("dmg", "spell", "fire")), listed(1, div(1), ladderListed("dmg", "spell")))
	a.indexed = []time.Time{now, now, now, now.Add(-20 * time.Hour)}
	ls.answers = map[string]searchAnswer{exactKey: a}
	res, _, _ := ls.run(t, context.Background(), item, m)
	if want := []string{"A similar item has sat unsold for 20 h at 1 divine."}; !slices.Equal(res.Cautions, want) {
		t.Errorf("cautions %q, want %q", res.Cautions, want)
	}
	if res.Confidence != ConfidenceLow || res.ConfidenceReason != "a similar item is not selling" || res.Headline != (Amount{Value: 3, Unit: UnitDivine}) {
		t.Errorf("%v %s %q", res.Headline, res.Confidence, res.ConfidenceReason)
	}
	if !res.Compared[0].Stuck || res.Compared[0].Divine != 1 {
		t.Errorf("compared[0] = %+v", res.Compared[0])
	}
}

// When poe.ninja gives a unique's headline, the trade pool's stuck listing
// gives no caution.
func TestRunStuckCautionOnlyForTradeHeadline(t *testing.T) {
	api := newFakeAPI(t)
	clock := newFakeClock()
	api.prices = []trade.Price{div(10), div(45)}
	spirit := map[string]any{"description": "+40 to Spirit", "domain": "explicit", "hash": "stat.explicit.stat_3981240776"}
	spell := map[string]any{"description": "30% increased Spell Damage", "domain": "explicit", "hash": "stat.explicit.stat_2974417149"}
	unique := func(mods ...any) map[string]any {
		return map[string]any{"name": "Tidebreaker", "baseType": "Runeforged Pointed Maul", "rarity": "Unique", "ilvl": 80, "explicitMods": mods}
	}
	// One lacking spell damage with two stats yours lacks (D 0.4, P 0.8:
	// little weight), unsold for 20 h at 10; one like yours at 45, which the
	// estimate leans on, so the 10 is stuck.
	fire := map[string]any{"description": "+30% to Fire Resistance", "domain": "explicit", "hash": "stat.explicit.stat_3372524247"}
	crit := map[string]any{"description": "20% increased Critical Hit Chance", "domain": "explicit", "hash": "stat.explicit.stat_587431675"}
	api.items = []map[string]any{unique(spirit, fire, crit), unique(spirit, spell)}
	api.indexed = []string{clock.Now().Add(-20 * time.Hour).UTC().Format(time.RFC3339), clock.Now().UTC().Format(time.RFC3339)}
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Tidebreaker", BaseType: "Runeforged Pointed Maul", ItemLevel: 80,
		Mods: []parser.Mod{{Type: parser.ModExplicit, Text: "+40 to Spirit"}, {Type: parser.ModExplicit, Text: "30% increased Spell Damage"}}}
	deps := api.deps(t, t.TempDir())
	deps.Clock = clock
	deps.Stats = fakeMatcher{
		"+40 to Spirit":              {ID: "explicit.stat_3981240776", Category: "explicit", Value: 40},
		"30% increased Spell Damage": {ID: "explicit.stat_2974417149", Category: "explicit", Value: 30},
	}
	res := Run(context.Background(), item, opts(), deps, nil)
	var trade *SourceResult
	for i := range res.Sources {
		if res.Sources[i].Source == SourceTrade {
			trade = &res.Sources[i]
		}
	}
	if res.HeadlineSource != SourceNinja || trade == nil || len(res.Compared) != 2 || !res.Compared[0].Stuck {
		t.Fatalf("headline from %q, compared %+v", res.HeadlineSource, res.Compared)
	}
	if len(res.Cautions) != 0 {
		t.Errorf("cautions %q", res.Cautions)
	}
}

// Mod data that could not be loaded is a caution; the error is a diagnostic.
func TestRunNoModDataCaution(t *testing.T) {
	item, _ := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{"T": n(5, div(3))})
	deps := ls.api.deps(t, ls.dir)
	deps.Stats, deps.Clock = &stats.Index{}, ls.clock
	res := Run(context.Background(), item, ls.opts, deps, nil)
	if want := []string{noModDataCaution}; !slices.Equal(res.Cautions, want) || noModDataCaution != "Mod data could not be loaded: no mod is in the price." {
		t.Errorf("cautions %q", res.Cautions)
	}
	// A matcher that matched no mod of this item is not a failed load.
	res, _, _ = ls.run(t, context.Background(), item, fakeMatcher{})
	if len(res.Cautions) != 1 || res.Cautions[0] == noModDataCaution {
		t.Errorf("unmatched mods: cautions %q", res.Cautions)
	}
}

// (c) Warnings are the cautions, then the diagnostics; the "treat it as a
// floor" warning of a relaxed search is a diagnostic.
func TestRunCautionsThenDiagnostics(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Text: "Something new in 1.0"})
	lb := ladderLabels(t, item, m)
	ls := newLadderSetup(t, map[string]searchAnswer{"dmg:80 spell:24 cast:12": n(9, div(12))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if want := []string{`1 mod is not in the price: "Something new in 1.0".`}; !slices.Equal(res.Cautions, want) {
		t.Errorf("cautions = %q, want %q", res.Cautions, want)
	}
	floor := "no listing has all your stats: priced from ones without " + lb[3] + " — treat it as a floor"
	if !slices.Contains(res.Diagnostics, floor) {
		t.Errorf("diagnostics = %q", res.Diagnostics)
	}
	if !slices.Equal(res.Warnings, append(slices.Clone(res.Cautions), res.Diagnostics...)) {
		t.Errorf("warnings = %q", res.Warnings)
	}
	// No item details: the asking-price estimator, nothing compared.
	if res.Basis != BasisAsks || len(res.Compared) != 0 || res.Like != 0 || res.ConfidenceReason != "" || len(res.Drivers) != 0 {
		t.Errorf("basis %q, compared %d", res.Basis, len(res.Compared))
	}
}

// The skipped-search and timeout cautions.
func TestRunSkippedAndTimeoutCautions(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	exact, near := n(2, div(4)), n(1, div(5))
	exact.restrict, near.restrict = 9, 9
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: exact, nearKey: near})
	ls.opts.Timeout = 15 * time.Second
	res, _, _ := ls.run(t, context.Background(), item, m)
	if !slices.Equal(res.Cautions, []string{skippedCaution}) || res.Warnings[0] != skippedCaution {
		t.Errorf("cautions = %q, warnings %q", res.Cautions, res.Warnings)
	}

	ls = newLadderSetup(t, map[string]searchAnswer{exactKey: n(5, div(3))})
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	res, _, _ = ls.run(t, ctx, item, m)
	if !slices.Equal(res.Cautions, []string{timeoutCaution}) {
		t.Errorf("cautions = %q", res.Cautions)
	}
}

// (d) poe.ninja and the bulk exchange give a market price.
func TestRunBasisMarket(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(45), div(60)}
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Tidebreaker", BaseType: "Runeforged Pointed Maul", ItemLevel: 80}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceNinja || res.Basis != BasisMarket {
		t.Errorf("unique: headline from %q, basis %q", res.HeadlineSource, res.Basis)
	}
	res = Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceNinja || res.Basis != BasisMarket {
		t.Errorf("currency: headline from %q, basis %q", res.HeadlineSource, res.Basis)
	}
	api.ninjaDown, api.scoutDown = true, true
	api.offers = map[string][]float64{"divine": {68, 69, 70, 71}}
	res = Run(context.Background(), currency("Divine Orb"), opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceExchange || res.Basis != BasisMarket {
		t.Errorf("exchange: headline from %q, basis %q", res.HeadlineSource, res.Basis)
	}
}

// The drivers: the user's value profile, heaviest first, open slots last.
func TestRunDrivers(t *testing.T) {
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3)}
	api.items = []map[string]any{listedHelmet("One", 10), listedHelmet("Two", 20), listedHelmet("Three", 30)}
	res := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil)
	var got []string
	for _, d := range res.Drivers {
		got = append(got, fmt.Sprintf("%.3f %s %s %s", d.Units, d.Label, d.Amount, d.Role))
	}
	// Rarity T1 valuable 1.5; Fire Resistance T3 normal 0.7; the helmet's
	// local Armour is left out; three open slots (a rare has 6 affixes).
	want := []string{
		"1.500 Rarity of Items found 19% valuable",
		"0.700 Total Elemental Resistance 35% normal",
		"0.900 Open slots 1 prefix, 2 suffixes ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("drivers =\n%q\nwant\n%q", got, want)
	}
}

// PoolFit gives the command line the pool's support and slope, recomputed
// from Result.Compared without changing it.
func TestPoolFit(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	same := ladderListed("dmg", "spell", "fire")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: listed(5, div(3), same), nearKey: listed(3, div(2), same)})
	res, _, _ := ls.run(t, context.Background(), item, m)
	before := fmt.Sprintf("%+v", res.Compared)
	support, slope := PoolFit(res)
	if math.Abs(support-8) > 1e-9 || slope != SlopeThin {
		t.Errorf("support %v, slope %v; want 8 and SlopeThin (eight equal listings: no spread)", support, slope)
	}
	if fmt.Sprintf("%+v", res.Compared) != before {
		t.Error("PoolFit changed the compared listings")
	}
	if s, b := PoolFit(&Result{}); s != 0 || b != 0 {
		t.Errorf("empty result: %v %v", s, b)
	}
}

// An Unset Ring and eight identical listings at 2 div, each with the implicit "Grants 1
// additional Skill Slot" (matcher value 0): 2 div, every listing "same", "same stats".
func TestPoolUnsetRing(t *testing.T) {
	ring := func() *ItemSummary {
		return &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
			{Text: "Grants 1 additional Skill Slot", Domain: "implicit", StatID: "implicit.stat_skill_slot", Role: modvalue.Normal},
			{Text: "+80 to maximum Life", Domain: "explicit", StatID: "explicit.stat_3299347043", Value: 80, Tier: "P2", Role: modvalue.Normal},
		}}
	}
	mine := ring()
	var ls []Listing
	for range 8 {
		item := ring()
		c := compareIn("Rings", mine, item)
		ls = append(ls, Listing{Divine: 2, Status: ListingUsed, Item: item, Cmp: &c, Standing: standingOf(c),
			Gap: gapOf(profileOf(mine, "Rings"), profileOf(item, "Rings"), c)})
	}
	e := estimatePoolWith(ls, "Rings", poolNow, defaultParams())
	if !approx(e.Value, 2) || e.Like != 8 || e.Confidence != ConfidenceHigh {
		t.Errorf("value %v, like %d, %s", e.Value, e.Like, e.Confidence)
	}
	for i, l := range ls {
		if l.Standing != StandingSame || l.Gap != "same stats" {
			t.Errorf("listing %d: %q %q", i, l.Standing, l.Gap)
		}
	}
}

// When the pool compares but cannot price (every listing far from the user's item), the
// asking-price estimate of the search used prices, and only that search's listings read "used":
// the exact search's two listings were "used" in its own estimate, not in this one.
func TestRunPoolUsedOnlyFromUsedSearch(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	far := ladderListed("cast", "crit", "attack", "rar", "spirit")
	exact := listed(2, div(5), far)
	exact.ids = []string{"E1", "E2"}
	near := listed(5, div(1), far)
	near.ids = []string{"E2", "N1", "N2", "N3", "N4"} // E2 again: used in the near estimate
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: exact, nearKey: near})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if res.Basis != BasisAsks || len(res.Compared) != 6 || s.URL != trade.SearchURL(testLeague, "S2") {
		t.Fatalf("basis %q, compared %d, source %+v", res.Basis, len(res.Compared), s)
	}
	used := map[string]ListingStatus{}
	for _, e := range s.Entries {
		used[e.ID] = e.Status
	}
	for _, l := range res.Compared {
		if w, ok := used[l.ID]; ok && l.Status != w || !ok && l.Status == ListingUsed {
			t.Errorf("listing %s: status %q (in the used search: %q)", l.ID, l.Status, used[l.ID])
		}
	}
}

// Nothing priced on its own, but the pool of two listings like yours does: the thin warning
// counts the pool's listings and the listings found.
func TestRunPooledThinWarning(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	same := ladderListed("dmg", "spell", "fire")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: listed(1, div(3), same), nearKey: listed(1, div(4), same)})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if res.Basis == BasisAsks || res.Listings != 2 || res.Headline.IsZero() || len(res.Compared) != 2 {
		t.Fatalf("basis %q, listings %d, headline %v, compared %d", res.Basis, res.Listings, res.Headline, len(res.Compared))
	}
	if !slices.Contains(res.Diagnostics, "only 2 listings resemble your item (2 found)") {
		t.Errorf("diagnostics %q, tried %q", res.Diagnostics, s.Tried)
	}
}

// The fresh-outlier rule through Run: the cheapest listing like yours, listed 6 minutes ago at a
// third of the next, is left out of the price and says so in the diagnostics.
func TestRunFreshOutlier(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	now := ls.clock.Now()
	same := ladderListed("dmg", "spell", "fire")
	a := join(listed(1, div(1), same), listed(4, div(3), same))
	a.indexed = []time.Time{now.Add(-6 * time.Minute), now.Add(-5 * time.Hour), now.Add(-4 * time.Hour), now.Add(-2 * time.Hour), now.Add(-8 * time.Hour)}
	ls.answers = map[string]searchAnswer{exactKey: a}
	res, _, _ := ls.run(t, context.Background(), item, m)
	want := "1 cheaper listing was listed 6 min ago and is likely to sell at once; it is not in the price."
	if !slices.Contains(res.Diagnostics, want) || slices.Contains(res.Cautions, want) {
		t.Errorf("cautions %q, diagnostics %q", res.Cautions, res.Diagnostics)
	}
	if res.Headline != (Amount{Value: 3, Unit: UnitDivine}) {
		t.Errorf("headline %v, want 3 divine", res.Headline)
	}
	// An hour old, it is in the price (a new setup: no cached search).
	a.indexed = slices.Clone(a.indexed)
	a.indexed[0] = now.Add(-time.Hour)
	ls = newLadderSetup(t, map[string]searchAnswer{exactKey: a})
	ls.clock.now = now
	res, _, _ = ls.run(t, context.Background(), item, m)
	if res.Headline != (Amount{Value: 1, Unit: UnitDivine}) || slices.ContainsFunc(res.Diagnostics, func(s string) bool { return strings.Contains(s, "sell at once") }) {
		t.Errorf("an hour old: headline %v, diagnostics %q", res.Headline, res.Diagnostics)
	}
}
