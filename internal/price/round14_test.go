package price

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// ---- the aggregator's interim update for an extra-socket item ----

// While the check runs, poe.ninja's update for an item with a socket above its class maximum is
// a floor too: basis above, the extra-socket reason, confidence at most low (the overlay shows
// no interim number at low confidence). A 2-socket control keeps today's update.
func TestRunExtraSocketAggregatorUpdateIsAFloor(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 3}
	aggregator := func(u Update) bool { return u.Source.Source == SourceNinja || u.Source.Source == SourceScout }
	for _, prices := range [][]trade.Price{nil, {div(45), div(60)}} {
		api := newFakeAPI(t)
		api.prices = prices
		_, ups := collect(t, func(ch chan<- Update) *Result {
			return Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), ch)
		})
		n := 0
		for _, u := range ups {
			if !aggregator(u) || u.Source.Estimate.IsZero() {
				continue
			}
			n++
			if u.Basis != BasisAbove || u.ConfidenceReason != extraSocketReason || u.Source.Confidence == ConfidenceHigh || u.Source.Confidence == ConfidenceMedium {
				t.Errorf("%d listings: %s update basis %q, reason %q, confidence %s; want above, %q, low",
					len(prices), u.Source.Source, u.Basis, u.ConfidenceReason, u.Source.Confidence, extraSocketReason)
			}
		}
		if n == 0 {
			t.Errorf("%d listings: no aggregator update with an estimate", len(prices))
		}
	}

	plain := *item
	plain.RuneSockets = 2
	api := newFakeAPI(t)
	_, ups := collect(t, func(ch chan<- Update) *Result {
		return Run(context.Background(), &plain, opts(), api.deps(t, t.TempDir()), ch)
	})
	for _, u := range ups {
		if aggregator(u) && !u.Source.Estimate.IsZero() && (u.Basis != "" || u.ConfidenceReason != "" || u.Source.Confidence != ConfidenceHigh) {
			t.Errorf("2 sockets: %s update basis %q, reason %q, confidence %s; want as before (none, none, high)",
				u.Source.Source, u.Basis, u.ConfidenceReason, u.Source.Confidence)
		}
	}
}

// f3-not-pooled: a unique with item details is priced by the pool; a price
// from listings with fewer sockets is still a floor there.
func TestRunUniqueFewerSocketsPooledIsAFloor(t *testing.T) {
	item := &parser.Item{Class: "Helmets", Rarity: parser.RarityUnique, Name: "Ladder Unique", BaseType: "Archon Crown", ItemLevel: 82, RuneSockets: 2,
		Mods: []parser.Mod{{Type: parser.ModExplicit, Text: ladderMods["spirit"].text}, {Type: parser.ModExplicit, Text: ladderMods["cold"].text}}}
	m := fakeMatcher{}
	for _, k := range []string{"spirit", "cold"} {
		lm := ladderMods[k]
		m[lm.text] = stats.Match{ID: lm.id, Category: "explicit", Value: lm.value}
	}
	listing := ladderListed("spirit", "cold")
	listing["name"], listing["rarity"], listing["sockets"] = "Ladder Unique", "Unique", []any{map[string]any{"group": 0, "type": "rune"}}
	ls := newLadderSetup(t, map[string]searchAnswer{"T total_augment_sockets:2": {}, "T": listed(4, div(2), listing)})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{"T total_augment_sockets:2", "T"}) {
		t.Fatalf("searches %q", q)
	}
	if !slices.ContainsFunc(res.Compared, func(l Listing) bool { return l.Cmp != nil && l.Status == ListingUsed }) {
		t.Fatalf("not priced by the pool: compared %+v", res.Compared)
	}
	if res.Basis != BasisAbove || res.Confidence != ConfidenceLow || res.BoundKind != BoundSearch || !strings.HasPrefix(res.BoundReason, "None is listed with 2 sockets: ") {
		t.Errorf("basis %q, confidence %s, bound %q %q; want above, low, the floor as the bound", res.Basis, res.Confidence, res.BoundKind, res.BoundReason)
	}
}

// f1-first-last: the aggregator's floor is the bound, and the other cautions (here a line the
// parser set aside, Part D) stay cautions (no "first caution" any more).
func TestRunExtraSocketFloorCautionFirst(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 3,
		Dropped: []string{"Unrevealed Desecrated Modifier"}}
	api := newFakeAPI(t)
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	want := []string{`1 mod is not in the price: "Unrevealed Desecrated Modifier".`}
	if res.HeadlineSource != SourceNinja || !slices.Equal(res.Cautions, want) || res.BoundReason != "poe.ninja prices this item without its extra socket: treat it as a floor." {
		t.Errorf("headline from %q, bound %q, cautions %q; want %q", res.HeadlineSource, res.BoundReason, res.Cautions, want)
	}
}

// f4-1-outside-pick: BetterBound belongs to the headline; when poe.ninja
// leads, a binding better listing in the trade pool does not set it.
func TestRunBetterBoundOnlyForTradeHeadline(t *testing.T) {
	spirit, spell := ladderMods["spirit"], ladderMods["spell"]
	unique := func(names ...string) map[string]any {
		l := ladderListed(names...)
		l["name"], l["baseType"], l["rarity"] = "Tidebreaker", "Runeforged Pointed Maul", "Unique"
		return l
	}
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Tidebreaker", BaseType: "Runeforged Pointed Maul", ItemLevel: 80,
		Mods: []parser.Mod{{Type: parser.ModExplicit, Text: spirit.text}, {Type: parser.ModExplicit, Text: spell.text}}}
	api := newFakeAPI(t)
	clock := newFakeClock()
	api.prices = []trade.Price{div(10), div(45)}
	// At 10, without the spell damage but with six more stats (clearly
	// better, not equal: no cheapest-equal cap), unsold for 20 h; like
	// yours at 45.
	api.items = []map[string]any{unique("spirit", "fire", "crit", "cold", "rar", "attack", "cast"), unique("spirit", "spell")}
	api.indexed = []string{clock.Now().Add(-20 * time.Hour).UTC().Format(time.RFC3339), clock.Now().UTC().Format(time.RFC3339)}
	deps := api.deps(t, t.TempDir())
	deps.Clock = clock
	deps.Stats = fakeMatcher{
		spirit.text: {ID: spirit.id, Category: "explicit", Value: spirit.value},
		spell.text:  {ID: spell.id, Category: "explicit", Value: spell.value},
	}
	res := Run(context.Background(), item, opts(), deps, nil)
	if res.HeadlineSource != SourceNinja {
		t.Fatalf("headline from %q, want poe.ninja", res.HeadlineSource)
	}
	sets := slices.IndexFunc(res.Compared, func(l Listing) bool { return l.Sets })
	if sets < 0 || res.Compared[sets].Divine != 10 || res.Compared[sets].Cmp.Deficit <= EqualDeficit {
		t.Fatalf("the trade pool is not bounded by the better listing: compared %+v", res.Compared)
	}
	for _, s := range res.Sources {
		if s.Source == SourceTrade && (s.Estimate.Value != 10 || s.Estimate.Unit != UnitDivine) {
			t.Fatalf("trade estimate %v, want the better listing's 10 divine", s.Estimate)
		}
	}
	if res.BetterBound {
		t.Error("BetterBound set while poe.ninja gives the headline")
	}
}

// m2-wiring: through Run, a clearly better tablet listing with other uses
// bounds the price and the caution names its uses.
func TestRunBetterTabletCautionNamesUses(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	listing := func(uses int, vals [4]int, extra ...any) map[string]any {
		ex := []any{
			map[string]any{"description": fmt.Sprintf("%d%% increased Pack Size in Map", vals[0]), "domain": "explicit", "hash": "stat.explicit.stat_2017682521"},
			map[string]any{"description": fmt.Sprintf("Map has %d%% increased Magic Monsters", vals[1]), "domain": "explicit", "hash": "stat.explicit.stat_3873704640"},
			map[string]any{"description": fmt.Sprintf("%d%% increased Stack size of Simulacrum Splinters found in Map", vals[2]), "domain": "explicit", "hash": "stat.explicit.stat_3836551197"},
			map[string]any{"description": fmt.Sprintf("Delirium Encounters in Map are %d%% more likely to spawn Unique Bosses", vals[3]), "domain": "explicit", "hash": "stat.explicit.stat_3962960008"},
		}
		return map[string]any{"name": "N", "baseType": "Delirium Precursor Tablet", "rarity": "Rare", "ilvl": 80, "corrupted": true,
			"implicitMods": []any{map[string]any{"description": fmt.Sprintf("Adds a Mirror of Delirium to a Map \n%d uses remaining", uses),
				"domain": "implicit", "hash": "stat.implicit.stat_3879011313"}},
			"explicitMods": append(ex, extra...)}
	}
	// Four like the user's (17 uses) at 1 divine; one with 10 uses at 0.5,
	// a little below on two rolls, well above on two and with two more
	// stats (D 0.37, P 2.20), listed 5 h ago.
	better := listing(10, [4]int{4, 70, 30, 4},
		map[string]any{"description": "Delirium Monsters in Map have 30% increased Pack Size", "domain": "explicit", "hash": "stat.explicit.stat_3465791711"},
		map[string]any{"description": "Delirium Fog in Map spawns 30% increased Fracturing Mirrors", "domain": "explicit", "hash": "stat.explicit.stat_551040294"})
	like := listing(17, [4]int{7, 16, 6, 5})
	api := newFakeAPI(t)
	clock := newFakeClock()
	api.prices = []trade.Price{div(0.5), div(1), div(1), div(1), div(1)}
	api.items = []map[string]any{better, like, like, like, like}
	old := clock.Now().Add(-5 * time.Hour).UTC().Format(time.RFC3339)
	api.indexed = []string{old, old, old, old, old}
	deps := api.deps(t, t.TempDir())
	deps.Stats, deps.Clock = snapshotStats(t), clock
	res := Run(context.Background(), tab, opts(), deps, nil)
	if !res.BetterBound || res.Basis != BasisBelow || res.BoundKind != BoundBetter || !strings.HasPrefix(res.BoundReason, "A clearly better item with 10 uses is listed at ") {
		t.Errorf("better bound %v, basis %q, bound %q %q", res.BetterBound, res.Basis, res.BoundKind, res.BoundReason)
	}
}

// q-sets: which listing Sets names when q falls between two listings: the
// one whose cumulative weight reaches q (the shipped step rule); the lower
// neighbour with the interpolated variant.
func TestQuantileSetsBetweenTwoListings(t *testing.T) {
	// Four at 4, 1, 3, 2 div, equal weight, D 0.3 (no equal cap): support
	// 4 × e^−0.09 > 3, q 0.30; cumulative 0.25 at 1, 0.50 at 2; positions
	// 0.125 (1) and 0.375 (2) around it.
	ls := func() []Listing {
		return []Listing{cl(4, 0.3, 0, 3*time.Hour), cl(1, 0.3, 0, 3*time.Hour), cl(3, 0.3, 0, 3*time.Hour), cl(2, 0.3, 0, 3*time.Hour)}
	}
	if e := pool(ls()); e.Sets != 3 {
		t.Errorf("shipped: sets %d (%v div), want 3 (the 2-div listing)", e.Sets, e.Value)
	}
	if e := withParams(ls(), func(p *estParams) { p.InterpolatedQuantile = true }); e.Sets != 1 {
		t.Errorf("interpolated variant: sets %d, want 1 (the lower neighbour, 1 div)", e.Sets)
	}
}

// i1-loose-support: the loose search decides on its count; far listings
// that price it end the climb without a "resemble your item" warning.
func TestRunLooseFarListingsPrice(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	far := ladderListed("dmg", "fire", "cold", "rar", "crit", "attack")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"dmg:90 spell:27": n(1, div(9)),
		"dmg:80":          listed(12, div(4), far),
	})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) == 0 || q[len(q)-1] != "dmg:80" {
		t.Fatalf("searches %q", q)
	}
	if res.Headline.IsZero() {
		t.Fatalf("no headline: %+v", res)
	}
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d, "only ") {
			t.Errorf("diagnostic %q: the loose search priced on its count", d)
		}
	}
}

// f2-fewer-boundary: a higher-level search that finds any listing prices
// the gem; the search with one socket fewer is not sent.
func TestRunCorruptedGemHigherFindsOne(t *testing.T) {
	ls := newLadderSetup(t, map[string]searchAnswer{gemExact: {}, gemHigher: n(1, div(5)), gemFewer: n(4, div(1))})
	ls.run(t, context.Background(), corruptedHerald(t), fakeMatcher{})
	if q := ls.queries(); !slices.Equal(q, []string{gemExact, gemHigher}) {
		t.Errorf("searches %q, want the exact and the higher-level one", q)
	}
}

// ---- a price inside a caution is numfmt.Num(v, 2) and the unit's word; Amount.String() does
// not change ----

func TestCautionAmounts(t *testing.T) {
	dv := func(v float64) Amount { return Amount{Value: v, Unit: UnitDivine} }
	xa := func(v float64) Amount { return Amount{Value: v, Unit: UnitExalted} }
	for _, c := range []struct {
		a    Amount
		want string
	}{
		{dv(3), "3 divine"}, {xa(63.86), "64 exalted"}, {xa(6.386), "6.4 exalted"},
		{dv(0.323), "0.32 divine"}, {dv(1.5), "1.5 divine"}, {xa(1), "1 exalted"},
	} {
		if got := cautionAmount(c.a); got != c.want {
			t.Errorf("cautionAmount(%v) = %q, want %q", c.a, got, c.want)
		}
	}
	if got := betterCaution(dv(3)); got != "A clearly better item is listed at 3 divine." {
		t.Errorf("better: %q", got)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	if got := stuckCaution(now.Add(-22*time.Hour), now, xa(1)); got != "A similar item has sat unsold for 22 h at 1 exalted." {
		t.Errorf("stuck: %q", got)
	}
	l := cl(0.323, 0.3, 1, 3*time.Hour)
	l.Cmp.UsesTerm, l.Item = 0.2, &ItemSummary{Uses: 7}
	if got := betterCautionOf(l, dv); got != "A clearly better item with 7 uses is listed at 0.32 divine." {
		t.Errorf("better with uses: %q", got)
	}
	if got := (Amount{Value: 3, Unit: UnitDivine}).String(); got != "3.00 divine" {
		t.Errorf("Amount.String() changed: %q", got)
	}
}

// ---- a tablet listing with other uses: the gap names the uses difference before any stat ----

func TestGapNamesUsesFirst(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	m := snapshotStats(t)
	mine := mineSummaryWith(tab, m, nil) // 17 uses
	listing := func(uses, packSize int) *ItemSummary {
		b, _ := json.Marshal(map[string]any{"name": "N", "baseType": "Delirium Precursor Tablet", "rarity": "Rare", "ilvl": 80, "corrupted": true,
			"implicitMods": []any{map[string]any{"description": fmt.Sprintf("Adds a Mirror of Delirium to a Map \n%d uses remaining", uses),
				"domain": "implicit", "hash": "stat.implicit.stat_3879011313"}},
			"explicitMods": []any{map[string]any{"description": fmt.Sprintf("%d%% increased Pack Size in Map", packSize), "domain": "explicit", "hash": "stat.explicit.stat_2017682521"}}})
		var d trade.ItemDetails
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return listedItemSummaryWith(d, m, nil, "Tablet")
	}
	gap := func(l *ItemSummary) string {
		return gapOf(profileOf(mine, "Tablet"), profileOf(l, "Tablet"), compareIn("Tablet", mine, l))
	}
	for _, c := range []struct {
		uses int
		want string
	}{{10, "7 fewer uses"}, {22, "5 more uses"}, {16, "1 fewer use"}, {18, "1 more use"}} {
		if got := gap(listing(c.uses, 7)); got != c.want {
			t.Errorf("%d uses: gap %q, want %q", c.uses, got, c.want)
		}
	}
	// Same uses: the stats speak as before.
	if got := gap(listing(17, 7)); strings.Contains(got, "use") {
		t.Errorf("17 uses: gap %q names the uses", got)
	}
}

// ---- when a clearly better listing bounds the price (a ceiling), the kind warning keeps what
// was given up but not "treat it as a floor" (the live Victory Suit: priced from listings
// without one stat, bounded by a better one) ----

func TestRunBetterBoundDropsFloorTail(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:1", "crit:1", "attack:1")
	keys := map[string]string{}
	for _, s := range PlannedLadder(trade.BuildQueryWith(item, m, fakeLookup{}, nil).Ladder) {
		keys[s.Step] = ladderKey(s.Search.Search.Query)
	}
	run := func(better bool) *Result {
		ls := newLadderSetup(t, nil)
		ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
		now := ls.clock.Now()
		// The search without the attack speed: four at 3 divine with the
		// other four stats (D 1.0); with better, one at 1 divine lacking
		// the attack speed too but with seven more stats (D 1.0, P 2.6),
		// listed 5 h ago.
		a := listed(4, div(3), ladderListed("dmg", "spell", "cast", "crit"))
		a.indexed = []time.Time{now, now, now, now}
		if better {
			a = join(a, listed(1, div(1), ladderListed("dmg", "spell", "cast", "crit", "rar", "fire", "cold", "mregen", "acc", "lph", "spirit")))
			a.indexed = []time.Time{now, now, now, now, now.Add(-5 * time.Hour)}
		}
		ls.answers = map[string]searchAnswer{keys["short 1"]: a}
		res, _, _ := ls.run(t, context.Background(), item, m)
		return res
	}
	kind := "no listing has all your stats: priced from ones without " + ladderMods["attack"].text
	res := run(true)
	if !res.BetterBound || res.Basis != BasisBelow || res.Headline != (Amount{Value: 1, Unit: UnitDivine}) {
		t.Fatalf("better bound %v, basis %q, headline %v", res.BetterBound, res.Basis, res.Headline)
	}
	if !slices.Contains(res.Diagnostics, kind) || slices.ContainsFunc(res.Diagnostics, func(d string) bool { return strings.Contains(d, "treat it as a floor") }) {
		t.Errorf("bounded: diagnostics %q, want %q without the floor tail", res.Diagnostics, kind)
	}
	// Without the better listing the warning keeps its tail.
	if res := run(false); res.BetterBound || !slices.Contains(res.Diagnostics, kind+" — treat it as a floor") {
		t.Errorf("not bounded: better bound %v, diagnostics %q", res.BetterBound, res.Diagnostics)
	}
}
