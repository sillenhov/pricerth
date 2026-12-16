package price

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/trade"
)

// ---- the search ladder, revision 4 (spec section 3): near, one stat short ----

// The searches of the helmet "dmg:1 spell:2 cast:3 fire:4" (units 1, 0.85,
// 0.7, 0.55: the resistance total has the fewest) and of the five-stat one
// "dmg:1 spell:2 cast:3 crit:3 fire:4" (units 1, 0.85, 0.7, 0.7, 0.55).
const (
	ring4Exact = "T dmg:90 spell:27 cast:14 fire:27"
	ring4Near  = "dmg:80 spell:24 cast:12 res:24"
	ring4Short = "dmg:80 spell:24 cast:12" // without the resistance total
	ring4All   = "dmg:90 spell:27 cast:14 res:27"
	top3       = "dmg:90 spell:27 cast:14"
	top2       = "dmg:90 spell:27"
	fiveExact  = "T dmg:90 spell:27 cast:14 crit:18 fire:27"
	fiveNear   = "dmg:80 spell:24 cast:12 crit:16 res:24"
	fiveShort1 = "dmg:80 spell:24 cast:12 crit:16" // without the resistance total
	fiveShort2 = "dmg:80 spell:24 cast:12"         // and without crit (a tie with cast: the later goes)
)

// The user's ring, live: exact 0, near 9 priced listings. Searches: exact
// and near, nothing else; the pool of both prices; Tried says "near".
func TestRunNear(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: listed(9, div(4), ladderListed("dmg", "spell", "cast", "fire"))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) {
		t.Fatalf("searches = %q", q)
	}
	if want := []string{"exact: 0 listings", "near: 9 listings"}; !slices.Equal(s.Tried, want) {
		t.Errorf("tried = %q, want %q", s.Tried, want)
	}
	if len(res.Compared) != 9 || res.Basis == BasisAsks || res.Headline.IsZero() || s.URL != trade.SearchURL(testLeague, "S2") {
		t.Errorf("compared %d, basis %q, headline %v, url %s", len(res.Compared), res.Basis, res.Headline, s.URL)
	}
}

// Near matched more listings than were fetched: the same search at 90 %
// follows (no wait); its Tried line says "any base".
func TestRunNearThenAll(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	a := listed(9, div(4), ladderListed("dmg", "spell", "cast", "fire"))
	a.total = 50
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: a})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near, ring4All}) {
		t.Errorf("searches = %q", q)
	}
	if len(s.Tried) != 3 || s.Tried[2] != "any base: 0 listings" {
		t.Errorf("tried = %q", s.Tried)
	}
}

// When near prices and its follow-up at 90 % prices too, the answer is the tighter search: its
// link, its note and its "used" marking (spec sections 3 and 4). Asking-price listings (no item
// details) and pooled listings alike.
func TestRunNearThenAllIsTheAnswer(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	nearAnswer := n(9, div(4))
	nearAnswer.total = 50
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: nearAnswer, ring4All: n(6, div(5))})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near, ring4All}) {
		t.Fatalf("searches = %q", q)
	}
	if s.URL != trade.SearchURL(testLeague, "S3") || !strings.Contains(s.Note, baseNote) || strings.Contains(s.Note, nearNote) {
		t.Errorf("url %s, note %q", s.URL, s.Note)
	}
	if !strings.HasSuffix(s.Tried[2], "(used)") || strings.HasSuffix(s.Tried[1], "(used)") {
		t.Errorf("tried = %q", s.Tried)
	}

	// Pooled: the link and the note are the follow-up's as well.
	same := ladderListed("dmg", "spell", "cast", "fire")
	pooledNear := listed(9, div(4), same)
	pooledNear.total = 50
	ls = newLadderSetup(t, map[string]searchAnswer{ring4Near: pooledNear, ring4All: listed(6, div(5), same)})
	_, s, _ = ls.run(t, context.Background(), item, m)
	if s.URL != trade.SearchURL(testLeague, "S3") || !strings.Contains(s.Note, baseNote) || strings.Contains(s.Note, nearNote) {
		t.Errorf("pooled: url %s, note %q", s.URL, s.Note)
	}

	// Exact, then near: the exact search stays the answer.
	ls = newLadderSetup(t, map[string]searchAnswer{ring4Exact: n(5, div(3)), ring4Near: n(6, div(5))})
	_, s, _ = ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) || s.URL != trade.SearchURL(testLeague, "S1") || strings.Contains(s.Note, nearNote) {
		t.Errorf("exact then near: searches %q, url %s, note %q", q, s.URL, s.Note)
	}
}

// Fetched means the ids fetched, not the listings kept: a search whose 10 matches were all
// fetched, one of them gone, is not followed.
func TestRunNearAllFetched(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	a := listed(10, div(4), ladderListed("dmg", "spell", "cast", "fire"))
	a.total, a.gone = 10, 1
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: a})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) {
		t.Errorf("searches = %q", q)
	}
}

// Near finds 1 listing; one stat short prices. The stat dropped is the one
// with the fewest value units — the Mana of the ring (0.85), not its
// resistances (1.70) though they come last in priority: here a spell damage
// T2 (0.85) against a resistance total of two T2 mods (1.7).
func TestRunOneStatShort(t *testing.T) {
	item, m := ladderHelmet(t, "rar:2", "dmg:1", "spell:2", "fire:2", "cold:2")
	lb := ladderLabels(t, item, m)
	const (
		exact = "T rar:18 dmg:90 spell:27 fire:27 cold:27"
		near  = "rar:16 dmg:80 spell:24 res:48"
		short = "rar:16 dmg:80 res:48"
	)
	ls := newLadderSetup(t, map[string]searchAnswer{
		near:  n(1, div(9)),
		short: listed(6, div(5), ladderListed("rar", "dmg", "fire", "cold")),
	})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{exact, near, short}) {
		t.Fatalf("searches = %q, labels %q", q, lb)
	}
	if want := []string{"exact: 0 listings", "near: 1 listing", "without " + lb[2] + ": 6 listings"}; !slices.Equal(s.Tried, want) {
		t.Errorf("tried = %q, want %q", s.Tried, want)
	}
}

// Five stats: near and both short searches empty → the core, then tightening. The first
// candidate (cast) is skipped unsent: every listing with the core and cast at 90 % has the stats
// of the second short search, which found nothing; crit is tried instead. Nothing is sent twice
// and the budget holds.
func TestRunShortEmptyThenCore(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:3", "fire:4")
	ls := newLadderSetup(t, map[string]searchAnswer{top2: n(20, div(2)), "dmg:90 spell:27 crit:18": n(9, div(4))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	want := []string{fiveExact, fiveNear, fiveShort1, fiveShort2, top2, "dmg:90 spell:27 crit:18"}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("searches = %q, want %q", q, want)
	}
	if res.Headline != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("headline %v", res.Headline)
	}
}

// The core that does not price goes straight to Loose.
func TestRunCoreThenLoose(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:3", "fire:4")
	ls := newLadderSetup(t, map[string]searchAnswer{"dmg:80": n(5, div(1))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	want := []string{fiveExact, fiveNear, fiveShort1, fiveShort2, top2, "dmg:80"}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("searches = %q, want %q", q, want)
	}
	if res.Headline != (Amount{Value: 1, Unit: UnitDivine}) || !hasPrefixNote(s, looseNote) {
		t.Errorf("headline %v, note %q", res.Headline, s.Note)
	}
}

// Three stats: the search one stat short would be the core: none; the
// tightening search of every stat at 90 % is within the empty near search,
// so it is not sent either.
func TestRunShortIsCore(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{top2: n(20, div(2))})
	ls.run(t, context.Background(), item, m)
	want := []string{exactKey, "dmg:80 spell:24 res:24", top2}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("searches = %q, want %q", q, want)
	}
	// With a near search that found 3 or more (but priced nothing), the
	// tightening search goes out.
	ls = newLadderSetup(t, map[string]searchAnswer{top2: n(20, div(2)), "dmg:80 spell:24 res:24": {prices: repeat(1, div(1)), total: 3}})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 4 || q[3] != "dmg:90 spell:27 res:27" {
		t.Errorf("near with 3 listings: searches = %q", q)
	}
}

// The exact search prices: near follows when it needs no wait, not when the
// search limiter would wait.
func TestRunExactThenNear(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Exact: listed(5, div(3), ladderListed("dmg", "spell", "cast", "fire"))})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) || ls.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if len(s.Tried) != 2 || s.Tried[1] != "near: 0 listings" {
		t.Errorf("tried = %q", s.Tried)
	}
	exact := listed(5, div(3), ladderListed("dmg", "spell", "cast", "fire"))
	exact.restrict = 2
	ls = newLadderSetup(t, map[string]searchAnswer{ring4Exact: exact})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact}) || ls.clock.total() != 0 {
		t.Errorf("limiter would wait: searches = %q, slept %s", q, ls.clock.total())
	}
}

// Near that prices is followed by the same search at 90 % only without a wait.
func TestRunNearThenAllNeedsNoWait(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	a := listed(9, div(4), ladderListed("dmg", "spell", "cast", "fire"))
	a.total, a.restrict = 50, 2
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: a})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) || ls.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
}

// Every step may wait for the limiter: 4 s is waited (fake clock) and the
// search runs; a wait above MaxLadderWait ends the ladder with the skipped
// caution.
func TestRunNearWaits(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	nearA := n(1, div(5))
	nearA.restrict = 4
	ls := newLadderSetup(t, map[string]searchAnswer{ring4Near: nearA, ring4Short: n(5, div(4))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near, ring4Short}) || ls.clock.total() != 4*time.Second {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if res.Headline != (Amount{Value: 4, Unit: UnitDivine}) || len(res.Cautions) != 0 {
		t.Errorf("headline %v, cautions %q", res.Headline, res.Cautions)
	}

	nearA.restrict = 12
	ls = newLadderSetup(t, map[string]searchAnswer{ring4Near: nearA, ring4Short: n(5, div(4))})
	ls.opts.Timeout = 60 * time.Second
	res, _, _ = ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{ring4Exact, ring4Near}) || ls.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if !slices.Equal(res.Cautions, []string{skippedCaution}) {
		t.Errorf("cautions = %q", res.Cautions)
	}
}

// Tightening waits for the limiter like every other step.
func TestRunTightenWaits(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	core := n(20, div(2))
	core.restrict = 3
	ls := newLadderSetup(t, map[string]searchAnswer{top2: core, "dmg:90 spell:27 res:27": n(9, div(4))})
	res, _, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 5 || q[4] != "dmg:90 spell:27 res:27" || ls.clock.total() != 3*time.Second {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if res.Headline != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("headline %v", res.Headline)
	}
}

// ---- interim updates carry the pool estimate so far (spec section 3) ----

// A three-search ladder: exact (2 listings), near (1), one stat short (5). The
// interim update after the second search is the pool estimate of the first
// two; a run whose third search finds nothing ends with that estimate; the
// final differs from it only by the third search's listings.
func TestRunInterimIsPoolSoFar(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	full := ladderListed("dmg", "spell", "cast", "fire")
	first := map[string]searchAnswer{
		ring4Exact: listed(2, div(3), full),
		ring4Near:  listed(1, div(6), full),
	}
	answers := func(third searchAnswer) map[string]searchAnswer {
		a := map[string]searchAnswer{ring4Short: third}
		for k, v := range first {
			a[k] = v
		}
		return a
	}
	ls := newLadderSetup(t, answers(listed(5, div(2), ladderListed("dmg", "spell", "cast"))))
	res, _, ups := ls.run(t, context.Background(), item, m)
	var interim *Update
	for i := range ups {
		u := &ups[i]
		if u.Source.Pending && u.Source.Note == refiningNote && len(u.Source.Entries) == 3 {
			interim = u
		}
	}
	if interim == nil {
		t.Fatalf("no interim with the first two searches' pool: %+v", ups)
	}
	// The same searches with an empty third: the final is the interim.
	ls2 := newLadderSetup(t, answers(searchAnswer{}))
	res2, _, _ := ls2.run(t, context.Background(), item, m)
	s := interim.Source
	if s.Estimate != res2.Headline || s.Low != res2.Low || s.High != res2.High || s.Listings != res2.Listings ||
		s.Confidence != res2.Confidence || interim.Basis != res2.Basis || interim.Like != res2.Like ||
		interim.ConfidenceReason != res2.ConfidenceReason {
		t.Errorf("interim %+v (%q %d %q)\nfinal without the third search: %v %v–%v %d %s (%q %d %q)", s, interim.Basis, interim.Like,
			interim.ConfidenceReason, res2.Headline, res2.Low, res2.High, res2.Listings, res2.Confidence, res2.Basis, res2.Like, res2.ConfidenceReason)
	}
	if len(res2.Compared) != 3 || len(res.Compared) != 8 {
		t.Errorf("compared: %d without the third search, %d with it", len(res2.Compared), len(res.Compared))
	}
	// The source note counts the exact search's listings in the pool, with no per-search price;
	// no thin warning beside a pool of 3 like yours.
	lb := ladderLabels(t, item, m)
	if s := res.Sources[0]; s.Note != "closest listings lack "+lb[3]+"; exact matches: 2" {
		t.Errorf("note %q", s.Note)
	}
	for _, d := range res2.Diagnostics {
		if strings.HasPrefix(d, "only ") {
			t.Errorf("thin warning beside the pool: %q", d)
		}
	}
	// Before the pool can price, the interim is the "searching…" form.
	for _, u := range ups {
		if u.Source.Pending && u.Source.Note != refiningNote && !strings.HasSuffix(u.Source.Note, "searching…") &&
			!strings.Contains(u.Source.Note, "waiting") {
			t.Errorf("interim note %q", u.Source.Note)
		}
	}

	// While the ladder sleeps for the rate limit, the note says so even
	// when the pool already has an estimate (the estimate stays); every
	// other interim with an estimate reads "refining…".
	near := first[ring4Near]
	near.restrict = 5
	first[ring4Near] = near
	ls3 := newLadderSetup(t, answers(listed(5, div(2), ladderListed("dmg", "spell", "cast"))))
	_, _, ups = ls3.run(t, context.Background(), item, m)
	var waiting, refining int
	for _, u := range ups {
		switch {
		case !u.Source.Pending || u.Source.Estimate.IsZero():
		case u.Source.Note == "waiting 5 s for the trade rate limit…":
			waiting++
			if u.Source.Estimate != s.Estimate || len(u.Source.Entries) != 3 || u.Basis != interim.Basis {
				t.Errorf("waiting interim %+v, want the pool estimate %v", u.Source, s.Estimate)
			}
		case u.Source.Note == refiningNote:
			refining++
		default:
			t.Errorf("interim with an estimate: note %q", u.Source.Note)
		}
	}
	if waiting != 1 || refining == 0 || ls3.clock.total() != 5*time.Second {
		t.Errorf("%d waiting and %d refining interims, slept %s", waiting, refining, ls3.clock.total())
	}
}

// The short searches drop the fewest units first; of equal units the later
// stat. The user's ring (trade TestLadderRing: rarity 2.55, lightning 1,
// mana 0.85, resistances 1.70): mana first, then lightning — not the
// resistances, though they come last in priority.
func TestDropOrder(t *testing.T) {
	ring := []trade.LadderStat{{Units: 2.55}, {Units: 1}, {Units: 0.85}, {Units: 1.7}}
	if got := dropOrder(ring); !slices.Equal(got, []int{2, 1, 3, 0}) {
		t.Errorf("ring: %v", got)
	}
	tie := []trade.LadderStat{{Units: 1}, {Units: 0.7}, {Units: 0.7}, {Units: 0.55}}
	if got := dropOrder(tie); !slices.Equal(got, []int{3, 2, 1, 0}) {
		t.Errorf("tie: %v", got)
	}
}
