package price

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// ---- the bound's sentence has its own field ----

// boundCase is what a check's bound must be: the two fields, BetterBound,
// and the bound's sentence never in Cautions.
func checkBound(t *testing.T, name string, res *Result, kind BoundKind, reason string, better bool) {
	t.Helper()
	if res.BoundKind != kind || res.BoundReason != reason || res.BetterBound != better {
		t.Errorf("%s: bound %q %q, better bound %v; want %q %q, %v", name, res.BoundKind, res.BoundReason, res.BetterBound, kind, reason, better)
	}
	if reason != "" && slices.Contains(res.Cautions, reason) {
		t.Errorf("%s: the bound's sentence is also a caution: %q", name, res.Cautions)
	}
}

// finalUpdate is the last update of source with an estimate that is not
// pending (the source's own answer).
func finalUpdate(ups []Update, source string) (Update, bool) {
	for i := len(ups) - 1; i >= 0; i-- {
		if u := ups[i]; u.Source.Source == source && !u.Source.Pending && !u.Source.Estimate.IsZero() {
			return u, true
		}
	}
	return Update{}, false
}

// Row 1: an aggregator's price for an item with an extra socket.
func TestRunBoundAggregator(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 3}
	api := newFakeAPI(t)
	res, ups := collect(t, func(ch chan<- Update) *Result {
		return Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), ch)
	})
	want := "poe.ninja prices this item without its extra socket: treat it as a floor."
	if res.HeadlineSource != SourceNinja {
		t.Fatalf("headline from %q", res.HeadlineSource)
	}
	checkBound(t, "result", res, BoundAggregator, want, false)
	if len(res.Cautions) != 0 {
		t.Errorf("cautions %q, want none", res.Cautions)
	}
	if u, ok := finalUpdate(ups, SourceNinja); !ok || u.BoundKind != BoundAggregator || u.BoundReason != want || u.Basis != BasisAbove {
		t.Errorf("poe.ninja update %+v (found %v): want the aggregator bound", u, ok)
	}
}

// Row 2: the trade source's price from a search that cannot find the item
// itself (here listings with one socket fewer).
func TestRunBoundSearch(t *testing.T) {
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
	ls.api.ninjaDown, ls.api.scoutDown = true, true
	res, _, ups := ls.run(t, context.Background(), item, m)
	want := "None is listed with 2 sockets: priced from ones with fewer."
	checkBound(t, "result", res, BoundSearch, want, false)
	if res.Basis != BasisAbove {
		t.Errorf("basis %q, want above", res.Basis)
	}
	if u, ok := finalUpdate(ups, SourceTrade); !ok || u.BoundKind != BoundSearch || u.BoundReason != want {
		t.Errorf("trade update %q %q (found %v): want the search bound", u.BoundKind, u.BoundReason, ok)
	}
}

// Row 3: the trade source's price bounded by a clearly better listing.
func TestRunBoundBetter(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	now := ls.clock.Now()
	a := join(listed(4, div(3), ladderListed("dmg", "spell", "fire")), listed(1, div(2), ladderListed("dmg", "fire", "rar", "crit", "attack", "cast", "cold")))
	a.indexed = []time.Time{now, now, now, now, now.Add(-5 * time.Hour)}
	ls.answers = map[string]searchAnswer{exactKey: a}
	res, _, ups := ls.run(t, context.Background(), item, m)
	want := "A clearly better item is listed at 2 divine."
	checkBound(t, "result", res, BoundBetter, want, true)
	if len(res.Cautions) != 0 {
		t.Errorf("cautions %q, want none", res.Cautions)
	}
	n := 0
	for _, u := range ups {
		if u.Source.Source != SourceTrade || u.Source.Estimate.IsZero() {
			continue
		}
		n++
		if u.BoundKind != BoundBetter || u.BoundReason != want {
			t.Errorf("trade update (pending %v) bound %q %q, want the better bound", u.Source.Pending, u.BoundKind, u.BoundReason)
		}
	}
	if n == 0 {
		t.Error("no trade update with an estimate")
	}
}

// Row 4: anything else has no bound, and its cautions are as before.
func TestRunBoundNone(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: n(5, div(3))})
	res, _, ups := ls.run(t, context.Background(), item, m)
	checkBound(t, "result", res, BoundNone, "", false)
	for _, u := range ups {
		if u.BoundKind != BoundNone || u.BoundReason != "" {
			t.Errorf("%s update bound %q %q, want none", u.Source.Source, u.BoundKind, u.BoundReason)
		}
	}
}

// A search bound and a binding better listing together: the search's
// sentence is the bound, the better listing's stays a caution, first.
// The kind warning loses its floor tail only
// when the trade source is the headline.
func TestCombineBoundSearchKeepsBetterCaution(t *testing.T) {
	r := &runner{plan: &trade.Plan{Kind: trade.KindSearch, Search: &trade.SearchRequest{}}, rates: &rateResolver{}}
	better := "A clearly better item is listed at 2 divine."
	trade := outcome{res: SourceResult{Source: SourceTrade, Estimate: Amount{Value: 3, Unit: UnitDivine}, Listings: 4},
		bound: "None is listed with 2 sockets: priced from ones with fewer.", better: better, stuck: "A similar item has sat unsold for 20 h at 1 divine."}
	res := &Result{}
	r.combine(res, []outcome{trade})
	checkBound(t, "search and better", res, BoundSearch, trade.bound, true)
	if want := []string{better, trade.stuck}; !slices.Equal(res.Cautions, want) {
		t.Errorf("cautions %q, want %q", res.Cautions, want)
	}

	kind := "no listing has all your stats: priced from ones without x" + floorTail
	tr := outcome{res: SourceResult{Source: SourceTrade, Estimate: Amount{Value: 3, Unit: UnitDivine}, Listings: 4},
		better: better, kind: kind, warnings: []string{kind}}
	res = &Result{}
	r.combine(res, []outcome{tr})
	checkBound(t, "trade headline", res, BoundBetter, better, true)
	if !slices.Contains(res.Warnings, strings.TrimSuffix(kind, floorTail)) {
		t.Errorf("trade headline: warnings %q, want the kind warning without its tail", res.Warnings)
	}
	// poe.ninja leads (the trade source has 2 listings): the warning keeps it.
	tr.res.Listings = 2
	ninja := outcome{res: SourceResult{Source: SourceNinja, Estimate: Amount{Value: 5, Unit: UnitDivine}, Confidence: ConfidenceHigh}}
	res = &Result{}
	r.combine(res, []outcome{tr, ninja})
	if res.HeadlineSource != SourceNinja || !slices.Contains(res.Warnings, kind) {
		t.Errorf("poe.ninja headline (%q): warnings %q, want %q", res.HeadlineSource, res.Warnings, kind)
	}
	checkBound(t, "poe.ninja headline", res, BoundNone, "", false)
}

// B11: an aggregator update without an estimate and an error update carry neither a bound nor a
// basis. poe.ninja down gives both: its error, then poe2scout, which has no price for it.
func TestRunExtraSocketAggregatorEmptyUpdates(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 3}
	api := newFakeAPI(t)
	api.ninjaDown = true
	_, ups := collect(t, func(ch chan<- Update) *Result {
		return Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), ch)
	})
	var seen []string
	for _, u := range ups {
		if u.Source.Source != SourceNinja && u.Source.Source != SourceScout || !u.Source.Estimate.IsZero() {
			continue
		}
		seen = append(seen, u.Source.Source)
		if u.Basis != "" || u.ConfidenceReason != "" || u.BoundKind != BoundNone || u.BoundReason != "" {
			t.Errorf("%s update without a price (err %v) has basis %q, reason %q, bound %q %q",
				u.Source.Source, u.Source.Err, u.Basis, u.ConfidenceReason, u.BoundKind, u.BoundReason)
		}
	}
	if !slices.Contains(seen, SourceNinja) || !slices.Contains(seen, SourceScout) {
		t.Errorf("aggregator updates without a price: %q, want poe.ninja's error and poe2scout's", seen)
	}
}

// ---- the search stopped at its limit says so ----

// The core prices and tightens until the budget (MaxFallbackSearches) is
// spent with more tightening planned: the trade note says the search
// stopped. A ladder that ends on its own does not.
func TestRunBudgetStopNote(t *testing.T) {
	stop := "Stopped after 5 more searches: checking again continues the search."
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:1", "crit:1", "attack:1")
	keys := map[string]string{}
	for _, s := range PlannedLadder(trade.BuildQueryWith(item, m, fakeLookup{}, nil).Ladder) {
		keys[s.Step] = ladderKey(s.Search.Search.Query)
	}
	ls := newLadderSetup(t, map[string]searchAnswer{
		keys["core"]:              listed(10, div(2), ladderListed("dmg", "spell")),
		"dmg:90 spell:27 crit:18": listed(9, div(6), ladderListed("dmg", "spell", "crit")),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if !slices.Contains(res.Diagnostics, stop) {
		t.Errorf("budget missing from Details: %q", res.Diagnostics)
	}
	if len(ls.queries()) != 6 || !strings.Contains(s.Note, stop) {
		t.Errorf("budget spent (%d searches): note %q, want %q", len(ls.queries()), s.Note, stop)
	}

	item, m = ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls = newLadderSetup(t, map[string]searchAnswer{"dmg:90 spell:27": n(1, div(9)), "dmg:80": n(12, div(4))})
	if _, s, _ = ls.run(t, context.Background(), item, m); strings.Contains(s.Note, "Stopped after") {
		t.Errorf("a ladder that ended on its own: note %q", s.Note)
	}
}

// ---- the check says, once, that its rate-limit state was not saved ----

func TestRunRateLimitStateNotSaved(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: n(5, div(3))})
	if err := os.MkdirAll(filepath.Join(ls.dir, "ratelimit.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
	res, _, _ := ls.run(t, context.Background(), item, m)
	n := 0
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d, "rate-limit state could not be saved (") && strings.HasSuffix(d, "): checks do not share it") {
			n++
		}
	}
	if n != 1 || slices.ContainsFunc(res.Cautions, func(c string) bool { return strings.Contains(c, "rate-limit") }) {
		t.Errorf("diagnostics %q, cautions %q: want the rate-limit warning once, in Details", res.Diagnostics, res.Cautions)
	}
}

// ---- a stale aggregator copy is not a current price ----

func TestStaleCopyCaution(t *testing.T) {
	if got := staleCopyCaution(SourceNinja, 5*time.Hour+10*time.Minute); got != "poe.ninja could not be reached: this price is 5 h old." {
		t.Errorf("known age: %q", got)
	}
	if got := staleCopyCaution(SourceScout, 0); got != "poe2scout could not be reached: this price is up to 24 h old." {
		t.Errorf("unknown age: %q", got)
	}
}

// poe.ninja priced the unique five hours ago and is down now: its cached
// copy is the headline, with the caution.
func TestRunStaleAggregatorCaution(t *testing.T) {
	item := &parser.Item{Class: "Two Hand Maces", Rarity: parser.RarityUnique, Name: "Marohi Erqi", BaseType: "Totemic Greatclub", ItemLevel: 80, RuneSockets: 2}
	dir := t.TempDir()
	api := newFakeAPI(t)
	if res := Run(context.Background(), item, opts(), api.deps(t, dir), nil); res.HeadlineSource != SourceNinja || slices.ContainsFunc(res.Cautions, func(c string) bool { return strings.Contains(c, "could not be reached") }) {
		t.Fatalf("fresh: headline from %q, cautions %q", res.HeadlineSource, res.Cautions)
	}
	// Age every cached poe.ninja answer by five hours, expired.
	files, _ := filepath.Glob(filepath.Join(dir, "http", "*.cache"))
	if len(files) == 0 {
		t.Fatal("no cached answers")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		head, body, _ := strings.Cut(string(b), "\n")
		var e map[string]any
		if err := json.Unmarshal([]byte(head), &e); err != nil {
			t.Fatal(err)
		}
		e["fetched"] = time.Now().Add(-5 * time.Hour).Format(time.RFC3339Nano)
		e["expires"] = time.Now().Add(-4 * time.Hour).Format(time.RFC3339Nano)
		nb, _ := json.Marshal(e)
		if err := os.WriteFile(f, append(append(nb, '\n'), body...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	api.ninjaDown = true
	res := Run(context.Background(), item, opts(), api.deps(t, dir), nil)
	want := "poe.ninja could not be reached: this price is 5 h old."
	if res.HeadlineSource != SourceNinja || !slices.Contains(res.Cautions, want) {
		t.Errorf("stale: headline from %q, cautions %q; want %q", res.HeadlineSource, res.Cautions, want)
	}
}

// B8 through a check: the listing whose name is a number is left out, the
// others price, and the trade note says one could not be read.
func TestRunUnreadableListingNote(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	good := ladderListed("dmg", "spell", "fire")
	bad := ladderListed("dmg", "spell", "fire")
	bad["name"] = 17
	a := listed(5, div(3), good)
	a.items[2] = bad
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: a})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if !strings.Contains(strings.Join(res.Diagnostics, " "), "1 listing could not be read") {
		t.Errorf("fetch failure missing from Details: %q", res.Diagnostics)
	}
	if !strings.Contains(s.Note, "1 listing could not be read") || s.Estimate.IsZero() {
		t.Errorf("note %q, estimate %v; want a price and the unreadable listing noted", s.Note, s.Estimate)
	}
}

// ---- --debug and --json recompute the pool on the check's clock ----

// A like listing at 1 div listed 10 min before the check is a fresh outlier
// then (about to sell: weight 0) but not a day later: PoolFit must give
// the support of the check, not of the moment it prints.
func TestPoolFitUsesTheCheckClock(t *testing.T) {
	ls := []Listing{cl(1, 0, 0, 10*time.Minute), cl(4, 0, 0, 5*time.Hour), cl(4, 0, 0, 6*time.Hour), cl(5, 0.3, 0, 7*time.Hour)}
	for i := range ls {
		ls[i].Status = ListingUsed
	}
	res := &Result{Compared: ls, EstimatedAt: poolNow}
	want := estimatePoolWith(slices.Clone(ls), "", poolNow, defaultParams())
	later := estimatePoolWith(slices.Clone(ls), "", poolNow.Add(24*time.Hour), defaultParams())
	if want.Fresh != 1 || later.Fresh != 0 || want.Support == later.Support {
		t.Fatalf("pool: fresh %d then, %d a day later; support %v and %v — the test needs the clock to matter", want.Fresh, later.Fresh, want.Support, later.Support)
	}
	if support, slope := PoolFit(res); support != want.Support || slope != want.Slope {
		t.Errorf("PoolFit %v, %v; want the check's %v, %v", support, slope, want.Support, want.Slope)
	}
}

// ---- a tablet's match follows its uses ----

// The tablet fixture has 17 uses: the same stats with 5 read 5/17 of the
// stat match, with 17 the stat match, with 34 17/34; a side without uses
// is unchanged.
func TestTabletMatchFollowsUses(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	m := snapshotStats(t)
	mine := mineSummaryWith(tab, m, nil)
	same := func(uses int) *ItemSummary {
		s := *mine
		s.Uses = uses
		return &s
	}
	base := compareIn("Tablet", mine, same(17)).Match
	if base <= 0 {
		t.Fatalf("stat match %v", base)
	}
	for _, c := range []struct {
		uses int
		want float64
	}{{17, base}, {5, base * 5 / 17}, {34, base * 17 / 34}, {0, base}} {
		if got := compareIn("Tablet", mine, same(c.uses)).Match; math.Abs(got-c.want) > 1e-12 {
			t.Errorf("%d uses: match %v, want %v", c.uses, got, c.want)
		}
	}
}

// ---- the calibration table's accuracy lines ----

func TestCalibAccuracyLines(t *testing.T) {
	c := func(fate string, conf Confidence, ratio float64) calibCase {
		return calibCase{fate: fate, conf: conf, price: 1, est: ratio, x: math.Log10(ratio)}
	}
	cases := []calibCase{
		c("sold", ConfidenceHigh, 1.2), c("sold", ConfidenceHigh, 0.4), c("stuck", ConfidenceHigh, 2.5), c("stuck", ConfidenceHigh, 1),
		c("sold", ConfidenceLow, 3), c("stuck", ConfidenceLow, 0.5),
	}
	var out strings.Builder
	writeCalibAccuracy(&out, cases, 2)
	for _, want := range []string{
		"  followed: 6 listings with an estimate (sold 3, stuck 3), no estimate 2\n",
		"  sold: median estimate/price 1.20x; within 2x of the estimate: 1 of 3 (33.3%); high 1 of 2, medium 0 of 0, low 0 of 1\n",
		"  gross high: sold 1 of 2, stuck 1 of 2\n",
		"  gross medium: sold 0 of 0, stuck 0 of 0\n",
		"  gross low: sold 0 of 1, stuck 0 of 1\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("table lacks %q:\n%s", want, out.String())
		}
	}
}

func TestUnreadableListingsAcrossSearchesAndCache(t *testing.T) {
	for _, others := range []int{0, 5} {
		item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
		bad := ladderListed("dmg", "spell", "fire")
		bad["name"] = 17
		ls := newLadderSetup(t, map[string]searchAnswer{
			exactKey: listed(1, div(3), bad),
			nearKey:  listed(others, div(4), ladderListed("dmg", "spell", "fire")),
		})
		for pass := range 2 {
			_, src, _ := ls.run(t, context.Background(), item, m)
			if strings.Count(src.Note, "exact: 1 listing could not be read") != 1 || src.Estimate.IsZero() != (others == 0) {
				t.Errorf("pass %d with %d other listings: %q, estimate %v", pass, others, src.Note, src.Estimate)
			}
		}
	}
}
