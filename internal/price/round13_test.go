package price

import (
	"context"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// ---- an aggregator prices the ordinary item ----

// An item with a socket above its class maximum: the trade search leads
// with any estimate; when it has none, poe.ninja's price is a floor (basis
// above, low confidence and an explicit bound reason). Without the
// extra socket poe.ninja leads as before.
func TestRunExtraSocketAggregatorIsAFloor(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 3}

	api := newFakeAPI(t)
	api.prices = []trade.Price{div(45), div(60)} // an estimate, too few listings to lead on their own
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceTrade || res.Headline.IsZero() {
		t.Errorf("2 listings: headline %v from %q, want the trade search's", res.Headline, res.HeadlineSource)
	}
	for _, c := range res.Cautions {
		if strings.Contains(c, "extra socket") {
			t.Errorf("trade leads, caution %q", c)
		}
	}

	api = newFakeAPI(t) // nothing listed
	res = Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceNinja {
		t.Fatalf("no listing: headline %v from %q, want poe.ninja's", res.Headline, res.HeadlineSource)
	}
	if res.Basis != BasisAbove || res.Confidence != ConfidenceLow || res.ConfidenceReason != "priced without its extra socket" {
		t.Errorf("basis %q, confidence %s, reason %q", res.Basis, res.Confidence, res.ConfidenceReason)
	}
	if want := "poe.ninja prices this item without its extra socket: treat it as a floor."; res.BoundKind != BoundAggregator || res.BoundReason != want || slices.Contains(res.Cautions, want) {
		t.Errorf("bound %q %q, cautions %q; want %q as the bound (round 15, B1)", res.BoundKind, res.BoundReason, res.Cautions, want)
	}

	plain := *item
	plain.RuneSockets = 2
	api = newFakeAPI(t)
	api.prices = []trade.Price{div(45), div(60)}
	res = Run(context.Background(), &plain, opts(), api.deps(t, t.TempDir()), nil)
	if res.HeadlineSource != SourceNinja || res.Basis != BasisMarket || res.Confidence == ConfidenceLow {
		t.Errorf("2 sockets: headline from %q, basis %q, confidence %s; want poe.ninja's market price as before", res.HeadlineSource, res.Basis, res.Confidence)
	}
	for _, c := range res.Cautions {
		if strings.Contains(c, "extra socket") {
			t.Errorf("2 sockets: caution %q", c)
		}
	}
}

// ---- a corrupted gem's fallbacks; floors ----

const (
	gemExact  = "T gem_level:18-18 gem_sockets:4"
	gemHigher = "T gem_level:18 gem_sockets:4"
	gemFewer  = "T gem_level:18-18 gem_sockets:3"
)

func corruptedHerald(t *testing.T) *parser.Item {
	t.Helper()
	return parsePath(t, filepath.Join("..", "trade", "testdata", "items", "gem_herald_of_ice_corrupted.txt"))
}

// F2.1: not listed at its level, priced from higher-level gems: a ceiling.
func TestRunCorruptedGemHigherLevel(t *testing.T) {
	ls := newLadderSetup(t, map[string]searchAnswer{gemHigher: n(4, div(13))})
	res, s, _ := ls.run(t, context.Background(), corruptedHerald(t), fakeMatcher{})
	if q := ls.queries(); !slices.Equal(q, []string{gemExact, gemHigher}) {
		t.Errorf("searches %q", q)
	}
	if len(s.Tried) != 2 || !strings.HasPrefix(s.Tried[1], "at a higher level: 4 listings") {
		t.Errorf("tried %q", s.Tried)
	}
	if !hasPrefixNote(s, "closest listings are a higher level") {
		t.Errorf("note %q", s.Note)
	}
	if res.Headline.IsZero() || res.HeadlineSource != SourceTrade || res.Basis != BasisBelow || res.Confidence != ConfidenceLow {
		t.Errorf("headline %v from %q, basis %q, confidence %s", res.Headline, res.HeadlineSource, res.Basis, res.Confidence)
	}
	if want := "None is listed at level 18: priced from higher-level gems."; res.BoundKind != BoundSearch || res.BoundReason != want || slices.Contains(res.Cautions, want) {
		t.Errorf("bound %q %q, cautions %q; want %q as the bound (round 15, B1)", res.BoundKind, res.BoundReason, res.Cautions, want)
	}
	for _, w := range res.Diagnostics { // Warnings are the cautions, then the diagnostics
		if strings.Contains(w, "level") || strings.Contains(w, "ceiling") {
			t.Errorf("diagnostic %q", w)
		}
	}
}

// F2.2 and F3: no higher-level gem either: one support socket fewer at its
// level, a floor; at most three searches.
func TestRunCorruptedGemFewerSockets(t *testing.T) {
	ls := newLadderSetup(t, map[string]searchAnswer{gemFewer: n(4, div(1))})
	res, s, _ := ls.run(t, context.Background(), corruptedHerald(t), fakeMatcher{})
	if q := ls.queries(); !slices.Equal(q, []string{gemExact, gemHigher, gemFewer}) {
		t.Errorf("searches %q", q)
	}
	if len(s.Tried) != 3 || !strings.HasPrefix(s.Tried[2], "with one socket fewer: 4 listings") {
		t.Errorf("tried %q", s.Tried)
	}
	if res.Headline.IsZero() || res.Basis != BasisAbove || res.Confidence != ConfidenceLow {
		t.Errorf("headline %v, basis %q, confidence %s", res.Headline, res.Basis, res.Confidence)
	}
	if want := "None is listed with 4 sockets: priced from ones with fewer."; res.BoundKind != BoundSearch || res.BoundReason != want || slices.Contains(res.Cautions, want) {
		t.Errorf("bound %q %q, cautions %q; want %q as the bound (round 15, B1)", res.BoundKind, res.BoundReason, res.Cautions, want)
	}
	for _, w := range res.Diagnostics { // Warnings are the cautions, then the diagnostics
		if strings.Contains(strings.ToLower(w), "none is listed") {
			t.Errorf("diagnostic %q: the floor is a caution only", w)
		}
	}
	// Nothing anywhere: three searches, no price.
	ls = newLadderSetup(t, map[string]searchAnswer{})
	if res, _, _ = ls.run(t, context.Background(), corruptedHerald(t), fakeMatcher{}); len(ls.queries()) != 3 || !res.Headline.IsZero() {
		t.Errorf("nothing listed: searches %q, headline %v", ls.queries(), res.Headline)
	}
}

// An uncorrupted gem: its one search, as before.
func TestRunUncorruptedGemNoFallback(t *testing.T) {
	gem := corruptedHerald(t)
	gem.Corrupted = false
	ls := newLadderSetup(t, map[string]searchAnswer{})
	ls.run(t, context.Background(), gem, fakeMatcher{})
	if q := ls.queries(); len(q) != 1 {
		t.Errorf("searches %q", q)
	}
}

// One fewer socket gives a low-confidence floor with a separate bound reason.
func TestRunUniqueFewerSocketsIsAFloor(t *testing.T) {
	howl := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "unique_alphas_howl_corrupted_2s.txt"))
	ls := newLadderSetup(t, map[string]searchAnswer{"T total_augment_sockets:2": {}, "T": n(8, div(2))})
	res, _, _ := ls.run(t, context.Background(), howl, fakeMatcher{})
	if res.HeadlineSource != SourceTrade || res.Basis != BasisAbove || res.Confidence != ConfidenceLow {
		t.Errorf("headline %v from %q, basis %q, confidence %s", res.Headline, res.HeadlineSource, res.Basis, res.Confidence)
	}
	if want := "None is listed with 2 sockets: priced from ones with fewer."; res.BoundKind != BoundSearch || res.BoundReason != want || slices.Contains(res.Cautions, want) {
		t.Errorf("bound %q %q, cautions %q; want %q as the bound (round 15, B1)", res.BoundKind, res.BoundReason, res.Cautions, want)
	}
	for _, w := range res.Diagnostics {
		if strings.Contains(strings.ToLower(w), "none is listed") {
			t.Errorf("diagnostic %q", w)
		}
	}
}

// ---- contract items ----

// F4.1: Result.BetterBound is set when the clearly better listing binds,
// and only then; the caution stays as it is.
func TestRunBetterBoundField(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	now := ls.clock.Now()
	a := join(listed(4, div(3), ladderListed("dmg", "spell", "fire")), listed(1, div(2), ladderListed("dmg", "fire", "rar", "crit", "attack", "cast", "cold")))
	a.indexed = []time.Time{now, now, now, now, now.Add(-5 * time.Hour)}
	ls.answers = map[string]searchAnswer{exactKey: a}
	res, _, _ := ls.run(t, context.Background(), item, m)
	if !res.BetterBound || res.BoundReason != "A clearly better item is listed at 2 divine." {
		t.Errorf("better bound %v, bound reason %q", res.BetterBound, res.BoundReason)
	}
	ls = newLadderSetup(t, map[string]searchAnswer{exactKey: listed(5, div(3), ladderListed("dmg", "spell", "fire"))})
	if res, _, _ = ls.run(t, context.Background(), item, m); res.BetterBound || res.Headline.IsZero() {
		t.Errorf("no better listing: better bound %v, headline %v", res.BetterBound, res.Headline)
	}
}

// F4.2: a tablet's uses implicit is in a property (its number is the Uses
// remaining row), on both sides.
func TestTabletUsesLineInProps(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	mine := mineSummaryWith(tab, snapshotStats(t), nil)
	found := false
	for _, m := range mine.Mods {
		if _, uses := trade.UsesRemaining(m.Text); uses {
			found = true
			if !m.InProps {
				t.Errorf("mine: %q not in props", m.Text)
			}
		}
	}
	if !found {
		t.Fatalf("no uses line in %+v", mine.Mods)
	}
	c := compareIn("Tablet", mine, mine)
	for _, d := range c.Mods {
		if d.Mine != nil {
			if _, uses := trade.UsesRemaining(d.Mine.Text); uses && !d.InProps() {
				t.Errorf("comparison row %q not in props", d.Mine.Text)
			}
		}
	}
}

// F4.3: a gem's sockets on the user's side are its support sockets.
func TestGemSummarySockets(t *testing.T) {
	if s := mineSummaryWith(corruptedHerald(t), nil, nil); s.Sockets != 4 {
		t.Errorf("sockets %d, want 4", s.Sockets)
	}
}

// At the core the count decides tighten or loose; the pool's support decides only whether the
// climb ends at the exact, near and short searches. A five-stat helmet: the core finds 10
// listings with only its two stats at 2 div, the first tightening search 9 lacking two stats at
// 6 div: the climb tightens and prices from them, a floor.
func TestRunCoreTightensOnCount(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:1", "crit:1", "attack:1")
	plan := trade.BuildQueryWith(item, m, fakeLookup{}, nil)
	keys := map[string]string{"exact": ladderKey(plan.Search.Query)}
	var steps []string
	for _, s := range PlannedLadder(plan.Ladder) {
		keys[s.Step] = ladderKey(s.Search.Search.Query)
		steps = append(steps, s.Step)
	}
	// The first tightening search, core + cast, is narrower than short 2,
	// which found nothing: skipped unsent. Then core + crit; the budget (5)
	// ends there.
	tighten := "dmg:90 spell:27 crit:18"
	if keys["core"] != "dmg:90 spell:27" {
		t.Fatalf("planned %q: %q", steps, keys)
	}
	ls := newLadderSetup(t, map[string]searchAnswer{
		keys["core"]: listed(10, div(2), ladderListed("dmg", "spell")),
		tighten:      listed(9, div(6), ladderListed("dmg", "spell", "crit")),
	})
	res, _, _ := ls.run(t, context.Background(), item, m)
	want := []string{keys["exact"], keys["near"], keys["short 1"], keys["short 2"], keys["core"], tighten}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("searches\n%q\nwant\n%q", q, want)
	}
	if res.Headline.Unit != UnitDivine || res.Headline.Value < 11.5 || res.Headline.Value > 12.5 {
		t.Errorf("headline %v, want about 12 divine", res.Headline)
	}
	floor := "no listing has all your stats: priced from ones without " + ladderMods["cast"].text + " and " + ladderMods["attack"].text + " — treat it as a floor"
	if !slices.Contains(res.Diagnostics, floor) {
		t.Errorf("diagnostics %q, want %q", res.Diagnostics, floor)
	}
}

// I-1 and m-7: no search prices on its count; the answer is the pool of
// everything found, priced from a fallback: its kind warning stays, and
// the thin warning names both counts.
func TestRunPooledFallbackKeepsItsWarning(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:1", "crit:1", "attack:1")
	keys := map[string]string{}
	for _, s := range PlannedLadder(trade.BuildQueryWith(item, m, fakeLookup{}, nil).Ladder) {
		keys[s.Step] = ladderKey(s.Search.Search.Query)
	}
	ls := newLadderSetup(t, map[string]searchAnswer{keys["core"]: listed(2, div(2), ladderListed("dmg", "spell"))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if res.Headline.IsZero() {
		t.Fatalf("no headline: %+v", res)
	}
	floor := "no listing has all your stats: priced from ones without " + ladderMods["cast"].text + ", " + ladderMods["crit"].text + " and " + ladderMods["attack"].text + " — treat it as a floor"
	if !slices.Contains(res.Diagnostics, floor) {
		t.Errorf("diagnostics %q, want %q", res.Diagnostics, floor)
	}
	thin := false
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d, "only ") {
			thin = true
			if !strings.HasSuffix(d, "resemble your item (2 found)") && !strings.HasSuffix(d, "resembles your item (2 found)") {
				t.Errorf("thin warning %q", d)
			}
		}
	}
	if !thin {
		t.Errorf("no thin warning in %q", res.Diagnostics)
	}
}

// m-1 (a1-exact-count): an exact search with enough listings, all far
// better than the item, does not end the climb.
func TestRunExactFarListingsClimb(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	far := ladderListed("dmg", "spell", "fire", "rar", "crit", "attack", "cast", "cold")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: listed(4, div(9), far)})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) <= 2 || q[1] != nearKey {
		t.Errorf("searches %q: the climb should go on past near", q)
	}
}

// m-1 (a1-own-entries): the support is the pool's so far, not the search's
// own listings: two listings like the item from the exact search and three
// far ones from near end the climb at near.
func TestRunEarlierListingsLiftThePool(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	like := ladderListed("dmg", "spell", "fire")
	far := ladderListed("dmg", "spell", "fire", "rar", "crit", "attack", "cast", "cold")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: listed(2, div(3), like), nearKey: listed(3, div(9), far)})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{exactKey, nearKey}) {
		t.Errorf("searches %q, want exact and near", q)
	}
}

// m-1 (b2-row-mine): a listing with a socket above the class maximum
// against an item without one gets the Sockets row.
func TestSocketsRowForTheListingsExtra(t *testing.T) {
	mine, theirs := &ItemSummary{Sockets: 2}, &ItemSummary{Sockets: 3}
	c := compareIn("Body Armours", mine, theirs)
	i := slices.IndexFunc(c.Props, func(d PropDiff) bool { return d.Name == "Sockets" })
	if i < 0 || c.Props[i].Mine != 2 || c.Props[i].Theirs != 3 {
		t.Errorf("rows %+v", c.Props)
	}
	if c.Surplus < SocketUnits-1e-9 {
		t.Errorf("surplus %v, want at least %v", c.Surplus, SocketUnits)
	}
}

// m-1 (c-fit-raw): the slope is fitted on the asks as at the user's uses: a
// tablet pool whose uses fall as its units rise prices as the same pool at
// equal uses.
func TestTabletPoolFitsAdjustedAsks(t *testing.T) {
	build := func(mixed bool) []Listing {
		var ls []Listing
		for i := range 10 {
			x := (float64(i) - 4.5) / 5
			adjusted := math.Pow(10, 0.3*x)
			l := cl(adjusted, max(0, -x), max(0, x), 3*time.Hour)
			l.Cmp.Units = 2 + x
			if mixed {
				uses := 17 - i
				l.Divine = adjusted * float64(uses) / 17
				l.Amount = l.Divine
				l.Cmp.UsesTerm = math.Log10(17 / float64(uses))
			}
			ls = append(ls, l)
		}
		return ls
	}
	e1 := estimatePoolWith(build(true), "Tablet", poolNow, defaultParams())
	e0 := estimatePoolWith(build(false), "Tablet", poolNow, defaultParams())
	if !e0.Fitted {
		t.Fatalf("equal uses: no fit (%+v)", e0)
	}
	if math.Abs(e1.Slope-e0.Slope) > 1e-9 || math.Abs(e1.Value-e0.Value) > 1e-9 {
		t.Errorf("mixed uses: slope %v value %v; equal uses: slope %v value %v", e1.Slope, e1.Value, e0.Slope, e0.Value)
	}
}

// A2's caution names the price the bound used. Equal uses (or not a tablet): "listed at
// {price}"; other uses: the listing's uses and its own ask.
func TestBetterCautionTabletUses(t *testing.T) {
	amount := func(d float64) Amount { return Amount{Value: d, Unit: UnitDivine} }
	l := Listing{Divine: 1, Item: &ItemSummary{Uses: 10}, Cmp: &Comparison{UsesTerm: math.Log10(17.0 / 10)}}
	if got, want := betterCautionOf(l, amount), "A clearly better item with 10 uses is listed at 1 divine."; got != want {
		t.Errorf("other uses: %q, want %q", got, want)
	}
	l.Item.Uses, l.Cmp.UsesTerm = 1, math.Log10(17.0)
	if got, want := betterCautionOf(l, amount), "A clearly better item with 1 use is listed at 1 divine."; got != want {
		t.Errorf("one use: %q, want %q", got, want)
	}
	l.Item.Uses, l.Cmp.UsesTerm = 17, 0
	if got, want := betterCautionOf(l, amount), "A clearly better item is listed at 1 divine."; got != want {
		t.Errorf("equal uses: %q, want %q", got, want)
	}
	if got, want := betterCautionOf(Listing{Divine: 2, Cmp: &Comparison{}}, amount), "A clearly better item is listed at 2 divine."; got != want {
		t.Errorf("not a tablet: %q, want %q", got, want)
	}
}

// The pool dump and the recorded pools' reload leave a corrupted item's quality properties as
// they are (B1): a round trip gives the same summary.
func TestDumpCorruptedRoundTrip(t *testing.T) {
	it := &parser.Item{Class: "Bows", Rarity: parser.RarityRare, BaseType: "Warmonger Bow", Corrupted: true, Quality: 0,
		Properties: map[string]float64{"Physical Damage": 241.5, "Attacks per Second": 1.35}}
	s := mineSummaryWith(it, nil, nil)
	printed := printedSummary(s)
	back, _ := poolItem("Bows", &printed)
	s2 := mineSummaryWith(back, nil, nil)
	v1, _ := propValue(s, "Physical Damage")
	vp, _ := propValue(&printed, "Physical Damage")
	v2, _ := propValue(s2, "Physical Damage")
	if v1 != 241.5 || vp != 241.5 || v2 != 241.5 {
		t.Errorf("summary %v, dumped %v, reloaded %v; want 241.5 each", v1, vp, v2)
	}
	rec := printedSummary(s)
	asLive(&rec, "Bows", modvalue.Default(), false)
	if v, _ := propValue(&rec, "Physical Damage"); v != 241.5 {
		t.Errorf("asLive: %v, want 241.5", v)
	}
	// Not corrupted: printed at its quality, scaled back to 20 %.
	it.Corrupted = false
	s = mineSummaryWith(it, nil, nil)
	printed = printedSummary(s)
	if v, _ := propValue(&printed, "Physical Damage"); math.Abs(v-241.5) > 1e-9 {
		t.Errorf("uncorrupted, dumped %v, want 241.5 (as printed at 0 %%)", v)
	}
	asLive(&printed, "Bows", modvalue.Default(), false)
	if v, _ := propValue(&printed, "Physical Damage"); math.Abs(v-241.5*1.2) > 1e-9 {
		t.Errorf("uncorrupted, asLive %v, want %v", v, 241.5*1.2)
	}
}

// The result cache's version moves with the summaries' new fields (Sockets, Uses, a corrupted
// item's own quality).
func TestResultCacheVersionBumped(t *testing.T) {
	if resultCacheVersion < 3 {
		t.Errorf("resultCacheVersion %d: results cached by round 11's build would show its summaries", resultCacheVersion)
	}
}

// The note of a search with fewer sockets does not say "one": at the class maximum it asks for
// no socket.
func TestFewerSocketsNote(t *testing.T) {
	if got := kindNote(&trade.FallbackSearch{Kind: trade.FallbackSockets, Sockets: 2}); got != "closest listings have fewer sockets" {
		t.Errorf("note %q", got)
	}
}

// The unmatched-mods caution joins its list like every other list (labelList).
func TestUnmatchedCautionJoin(t *testing.T) {
	for _, c := range []struct {
		mods []string
		want string
	}{
		{[]string{"A"}, `1 mod is not in the price: "A".`},
		{[]string{"A", "B"}, `2 mods are not in the price: "A" and "B".`},
		{[]string{"A", "B", "C"}, `3 mods are not in the price: "A", "B" and "C".`},
		{[]string{"A", "B", "C", "D", "E"}, `5 mods are not in the price: "A", "B", "C" and 2 more.`},
	} {
		if got := (cautionFacts{Unmatched: c.mods}).cautions(); len(got) != 1 || got[0] != c.want {
			t.Errorf("%q: %q, want %q", c.mods, got, c.want)
		}
	}
}

// Part D: a line the parser set aside (parser.Item.Dropped: an advanced
// copy's modifier line without a header, such as an unrevealed desecrated
// modifier) is named by the unmatched-mods caution instead of vanishing from
// the price; nothing else changes.
func TestRunDroppedLineInCaution(t *testing.T) {
	for _, c := range []struct {
		dropped []string
		want    []string
	}{
		{[]string{"Unrevealed Desecrated Modifier"}, []string{`1 mod is not in the price: "Unrevealed Desecrated Modifier".`}},
		{nil, nil},
	} {
		api := newFakeAPI(t)
		api.prices = repeat(3, div(1)) // the exact search prices: no thin-result warning
		item := rareHelmet()
		item.Dropped = c.dropped
		res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
		if !slices.Equal(res.Cautions, c.want) || len(res.Diagnostics) != 0 {
			t.Errorf("dropped %q: cautions %q, diagnostics %q; want %q", c.dropped, res.Cautions, res.Diagnostics, c.want)
		}
	}
}
