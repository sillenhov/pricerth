package price

import (
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// ---- the fallback ladder (spec 2026-12-15-hard-stat-fallback-design.md §3, §4) ----

// ladderMod is a mod of the ladder tests: its text, trade stat and value.
type ladderMod struct {
	text, id string
	value    float64
}

// ladderMods are the mods of the ladder tests by short name (real stat ids).
var ladderMods = map[string]ladderMod{
	"dmg":    {"100% increased Damage", "explicit.stat_2154246560", 100},
	"acc":    {"+100 to Accuracy Rating", "explicit.stat_803737631", 100},   // minor
	"lph":    {"Grants 5 Life per Enemy Hit", "explicit.stat_821021828", 5}, // minor
	"spirit": {"+40 to Spirit", "explicit.stat_3981240776", 40},             // valuable
	"spell":  {"30% increased Spell Damage", "explicit.stat_2974417149", 30},
	"cast":   {"15% increased Cast Speed", "explicit.stat_2891184298", 15},
	"crit":   {"20% increased Critical Hit Chance", "explicit.stat_587431675", 20},
	"mregen": {"20% increased Mana Regeneration Rate", "explicit.stat_789117908", 20}, // minor
	"attack": {"10% increased Attack Speed", "explicit.stat_681332047", 10},
	"rar":    {"20% increased Rarity of Items found", "explicit.stat_3917489142", 20},
	"fire":   {"+30% to Fire Resistance", "explicit.stat_3372524247", 30},
	"cold":   {"+30% to Cold Resistance", "explicit.stat_4220027924", 30},
}

// ladderNames are the short names of the stat ids the ladder searches use.
var ladderNames = func() map[string]string {
	m := map[string]string{"pseudo.pseudo_total_elemental_resistance": "res"}
	for name, lm := range ladderMods {
		m[lm.id] = name
	}
	return m
}()

// ladderKey renders an item search compactly: "T " when the base type is
// kept, then "name:min" per stat filter, then the defence totals.
// "T dmg:90 spell:27", "dmg:80 es:279".
func ladderKey(q trade.Query) string {
	var parts []string
	if q.Type != "" || q.Name != "" {
		parts = append(parts, "T")
	}
	for _, g := range q.Stats {
		for _, f := range g.Filters {
			n := ladderNames[f.ID]
			if n == "" {
				n = f.ID
			}
			if f.Value != nil && f.Value.Min != nil {
				n += ":" + strconv.FormatFloat(*f.Value.Min, 'f', -1, 64)
			}
			parts = append(parts, n)
		}
	}
	if eq := q.Filters[trade.GroupEquipment]; eq != nil {
		for _, id := range []string{"ar", "ev", "es", "total_augment_sockets"} {
			if f, ok := eq.Filters[id]; ok && f.Min != nil {
				parts = append(parts, id+":"+strconv.FormatFloat(*f.Min, 'f', -1, 64))
			}
		}
	}
	if misc := q.Filters[trade.GroupMisc]; misc != nil { // a gem's
		for _, id := range []string{"gem_level", "gem_sockets"} {
			if f, ok := misc.Filters[id]; ok && f.Min != nil {
				k := id + ":" + strconv.FormatFloat(*f.Min, 'f', -1, 64)
				if f.Max != nil {
					k += "-" + strconv.FormatFloat(*f.Max, 'f', -1, 64)
				}
				parts = append(parts, k)
			}
		}
	}
	return strings.Join(parts, " ")
}

// ladderHelmet is a rare helmet with the named mods, "name:tier" each, and
// the matcher for them.
func ladderHelmet(t *testing.T, spec ...string) (*parser.Item, fakeMatcher) {
	t.Helper()
	item := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, Name: "Ladder Crown", BaseType: "Archon Crown", ItemLevel: 82}
	m := fakeMatcher{}
	for _, s := range spec {
		name, tier, _ := strings.Cut(s, ":")
		lm, ok := ladderMods[name]
		if !ok {
			t.Fatalf("no ladder mod %q", name)
		}
		n, _ := strconv.Atoi(tier)
		item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: n, Text: lm.text})
		m[lm.text] = stats.Match{ID: lm.id, Category: "explicit", Value: lm.value}
	}
	return item, m
}

// ladderLabels are the labels of the item's ladder stats, priority order.
func ladderLabels(t *testing.T, item *parser.Item, m fakeMatcher) []string {
	t.Helper()
	p := trade.BuildQueryWith(item, m, fakeLookup{}, nil)
	var out []string
	for _, s := range p.Ladder.Stats() {
		out = append(out, s.Label)
	}
	return out
}

// fakeClock is the rate limiter's clock in the ladder tests: Sleep returns at
// once and moves the time on.
type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	slept   time.Duration
	onSleep func() // called by every Sleep before it returns
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Now()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	if c.onSleep != nil {
		c.onSleep()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	c.slept += d
	return nil
}

func (c *fakeClock) total() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.slept
}

// ladderRun prices item with the fake API answering by answers (missing
// keys find nothing), a fake limiter clock and the given cache dir ("" = a
// new one); it returns the result, the trade source and the updates.
type ladderSetup struct {
	api     *fakeAPI
	clock   *fakeClock
	dir     string
	opts    Options
	answers map[string]searchAnswer
}

func newLadderSetup(t *testing.T, answers map[string]searchAnswer) *ladderSetup {
	ls := &ladderSetup{api: newFakeAPI(t), clock: newFakeClock(), dir: t.TempDir(), opts: opts(), answers: answers}
	// The check's default timeout: waits up to MaxLadderWait fit before its
	// deadline (the fake clock never sleeps).
	ls.opts.Timeout = defaultTimeout
	ls.api.answer = func(key string) searchAnswer { return ls.answers[key] }
	return ls
}

func (ls *ladderSetup) run(t *testing.T, ctx context.Context, item *parser.Item, m fakeMatcher) (*Result, SourceResult, []Update) {
	t.Helper()
	deps := ls.api.deps(t, ls.dir)
	deps.Stats, deps.Clock = m, ls.clock
	res, ups := collect(t, func(ch chan<- Update) *Result { return Run(ctx, item, ls.opts, deps, ch) })
	for _, s := range res.Sources {
		if s.Source == SourceTrade {
			return res, s, ups
		}
	}
	t.Fatalf("no trade source in %+v", res.Sources)
	return nil, SourceResult{}, nil
}

func (ls *ladderSetup) queries() []string {
	ls.api.mu.Lock()
	defer ls.api.mu.Unlock()
	return append([]string(nil), ls.api.queries...)
}

func n(k int, p trade.Price) searchAnswer { return searchAnswer{prices: repeat(k, p)} }

func hasPrefixNote(s SourceResult, prefix string) bool { return strings.HasPrefix(s.Note, prefix) }

// The exact search prices: no ladder; only the near search runs, for the
// pool (estimator spec 8.4).
func TestRunExactPricesNoFallback(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": n(5, div(3))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != exactKey+"|"+nearKey {
		t.Errorf("searches = %q", q)
	}
	if res.Headline != (Amount{Value: 3, Unit: UnitDivine}) || len(res.Warnings) != 0 || s.Note != "" ||
		strings.Join(s.Tried, "|") != "exact: 5 listings, ~3 divine (used)|near: 0 listings" {
		t.Errorf("headline %v, warnings %q, source %+v", res.Headline, res.Warnings, s)
	}
}

func TestSlowSearchBudget(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	for _, tc := range []struct {
		name        string
		elapsed     time.Duration
		exact, near int
		want        int
	}{
		{"slow optional comparison", 4 * time.Second, 8, 8, 1},
		{"thin result and time for one more search", 9 * time.Second, 2, 1, 2},
		{"thin result without time for another search", 13 * time.Second, 2, 8, 1},
		{"no estimate yet", 13 * time.Second, 0, 8, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ls := newLadderSetup(t, map[string]searchAnswer{exactKey: n(tc.exact, div(4)), nearKey: n(tc.near, div(5))})
			ls.api.answer = func(key string) searchAnswer {
				ls.clock.Sleep(context.Background(), tc.elapsed)
				return ls.answers[key]
			}
			res, s, _ := ls.run(t, context.Background(), item, m)
			if q := ls.queries(); len(q) != tc.want || res.Headline.IsZero() || strings.Contains(strings.Join(res.Cautions, " "), timeoutCaution) {
				t.Fatalf("searches %q, price %v, cautions %v", q, res.Headline, res.Cautions)
			}
			if tc.exact > 0 && !strings.Contains(s.Note, slowSearchNote) {
				t.Fatalf("missing explanation for stopping early: %q", s.Note)
			}
		})
	}
}

func TestSlowSearchUsesCachedComparison(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: n(8, div(4)), nearKey: n(8, div(5))})
	ls.run(t, context.Background(), item, m)
	// Only the first search needs to go out on the next check.
	plan := trade.BuildQuery(item, m, fakeLookup{})
	rc := newResultCache(ls.dir, nil)
	if err := os.Remove(rc.file(cacheKey("search", ls.opts.League, plan.Search))); err != nil {
		t.Fatal(err)
	}
	ls.api.answer = func(key string) searchAnswer {
		ls.clock.Sleep(context.Background(), 13*time.Second)
		return ls.answers[key]
	}
	res, s, _ := ls.run(t, context.Background(), item, m)
	if len(ls.queries()) != 3 || len(s.Tried) != 2 || strings.Contains(s.Note, slowSearchNote) || res.Headline.IsZero() {
		t.Fatalf("searches %q, tried %q, note %q", ls.queries(), s.Tried, s.Note)
	}
}

type fetchGate struct {
	http.RoundTripper
	ready <-chan struct{}
}

func (g fetchGate) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.Contains(req.URL.Path, "/fetch/") && req.URL.Query().Get("query") == "S1" {
		select {
		case <-g.ready:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	return g.RoundTripper.RoundTrip(req)
}

func TestSlowSearchOverlapsNearLookupWithExactFetch(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	exact := n(20, div(4))
	exact.total = 124
	ls := newLadderSetup(t, map[string]searchAnswer{exactKey: exact, nearKey: n(20, div(3))})
	ready := make(chan struct{})
	var once sync.Once
	ls.api.answer = func(key string) searchAnswer {
		if key == exactKey {
			ls.clock.Sleep(context.Background(), 4*time.Second)
		} else if key == nearKey {
			once.Do(func() { close(ready) })
		}
		return ls.answers[key]
	}
	deps := ls.api.deps(t, ls.dir)
	deps.Stats, deps.Clock = m, ls.clock
	deps.HTTP.Transport = fetchGate{deps.HTTP.Transport, ready}
	res, updates := collect(t, func(ch chan<- Update) *Result {
		return Run(context.Background(), item, ls.opts, deps, ch)
	})
	if q := ls.queries(); strings.Join(q, "|") != exactKey+"|"+nearKey || ls.api.count("fetch") != 4 {
		t.Fatalf("expected 2 searches, 4 fetches, got %q and %d fetches", q, ls.api.count("fetch"))
	}
	if res.Headline.IsZero() || len(updates) != 3 || !updates[0].Source.Pending || updates[0].Source.Total != exact.total ||
		!updates[0].Source.Estimate.IsZero() || !updates[1].Source.Pending || updates[1].Source.Estimate.IsZero() ||
		len(updates[1].Source.Tried) != 1 || len(updates[2].Source.Tried) != 2 {
		t.Fatalf("missing price or incorrect order, price %v, %d updates", res.Headline, len(updates))
	}
}

// The near search prices: its note, no warning, no cap (16 listings: a
// window of 8, high confidence); all 16 were fetched, so nothing follows
// (spec section 3, step 2).
func TestRunNearPrices(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{nearKey: n(16, div(3))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != exactKey+"|"+nearKey {
		t.Errorf("searches = %q", q)
	}
	if !hasPrefixNote(s, nearNote) || len(res.Warnings) != 0 || s.Confidence != ConfidenceHigh ||
		res.Headline != (Amount{Value: 3, Unit: UnitDivine}) || s.URL != trade.SearchURL(testLeague, "S2") {
		t.Errorf("headline %v, warnings %q, source %+v", res.Headline, res.Warnings, s)
	}
	if want := "exact: 0 listings|near: 16 listings, ~3 divine (used)"; strings.Join(s.Tried, "|") != want {
		t.Errorf("tried = %q, want %q", s.Tried, want)
	}
}

// n = 4: near and the search without the stat with the fewest units (the
// resistance total) find nothing, the core (top 2) prices; tightening skips
// cast speed (every listing with it is inside the empty short search) and
// adds the resistance total: the answer is that three-stat search.
func TestRunCoreThenTighten(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	lb := ladderLabels(t, item, m)
	ls := newLadderSetup(t, map[string]searchAnswer{
		"dmg:90 spell:27":         n(20, div(5)),
		"dmg:90 spell:27 res:27":  n(9, div(12)),
		"dmg:90 spell:27 cast:14": n(20, div(1)), // never asked
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	want := []string{"T dmg:90 spell:27 cast:14 fire:27", "dmg:80 spell:24 cast:12 res:24", "dmg:80 spell:24 cast:12", "dmg:90 spell:27", "dmg:90 spell:27 res:27"}
	if q := ls.queries(); strings.Join(q, "|") != strings.Join(want, "|") {
		t.Errorf("searches =\n%q\nwant\n%q", q, want)
	}
	if lb[3] != "+30% total Elemental Resistance" {
		t.Fatalf("labels = %q", lb)
	}
	if res.Low.Unit != UnitDivine || res.Low.Value < 12 || s.URL != trade.SearchURL(testLeague, "S5") || s.Listings != 5 || s.Total != 9 {
		t.Errorf("low %v, source %+v", res.Low, s)
	}
	if !hasPrefixNote(s, "closest listings lack "+lb[2]) {
		t.Errorf("note = %q", s.Note)
	}
	if w := "no listing has all your stats: priced from ones without " + lb[2] + " — treat it as a floor"; !hasWarning(res, w) {
		t.Errorf("warnings = %q, want %q", res.Warnings, w)
	}
	if s.Confidence != ConfidenceMedium || res.Confidence != ConfidenceMedium {
		t.Errorf("confidence %s / %s, want medium", s.Confidence, res.Confidence)
	}
	wantTried := []string{
		"exact: 0 listings",
		"near: 0 listings",
		"without " + lb[3] + ": 0 listings",
		"without " + lb[2] + " and " + lb[3] + ": 20 listings, ~5 divine",
		"without " + lb[2] + ": 9 listings, ~12 divine (used)",
	}
	if strings.Join(s.Tried, "|") != strings.Join(wantTried, "|") {
		t.Errorf("tried =\n%q\nwant\n%q", s.Tried, wantTried)
	}
}

// The core does not price, the loose one does (no top-1 search).
func TestRunLooseWhenCoreFails(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"dmg:90 spell:27": n(1, div(9)),
		"dmg:90":          n(2, div(7)), // never asked
		"dmg:80":          n(12, div(4)),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != "T dmg:90 spell:27 cast:14|dmg:80 spell:24 cast:12|dmg:90 spell:27|dmg:80" {
		t.Errorf("searches = %q", q)
	}
	if !hasPrefixNote(s, "closest listings have weaker rolls") || !hasWarning(res, "priced from similar items — treat it as a floor") ||
		s.Confidence != ConfidenceLow || res.Headline != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("headline %v, warnings %q, source %+v", res.Headline, res.Warnings, s)
	}
	if got := s.Tried[len(s.Tried)-1]; got != "weaker rolls: 12 listings, ~4 divine (used)" {
		t.Errorf("tried = %q", s.Tried)
	}
}

// Near matched 5 listings but priced nothing (one fetched); the core prices
// and every addition prices: the answer is every stat on any base, not
// capped (16 listings: 8 used, high).
func TestRunAllStatsAnyBase(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"dmg:80 spell:24 cast:12": {prices: repeat(1, div(9)), total: 5},
		"dmg:90 spell:27":         n(20, div(5)),
		"dmg:90 spell:27 cast:14": n(16, div(6)),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if !hasPrefixNote(s, "same stats on other bases") || len(res.Warnings) != 0 || s.Confidence != ConfidenceHigh ||
		res.Headline != (Amount{Value: 6, Unit: UnitDivine}) {
		t.Errorf("headline %v, warnings %q, source %+v", res.Headline, res.Warnings, s)
	}
	if got := s.Tried[len(s.Tried)-1]; got != "any base: 16 listings, ~6 divine (used)" {
		t.Errorf("tried = %q", s.Tried)
	}
}

// A core with fewer than MinTightenListings listings in total is not
// tightened.
func TestRunTightenStopsWhenThin(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:4")
	ls := newLadderSetup(t, map[string]searchAnswer{"dmg:90 spell:27": n(6, div(5))})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != "T dmg:90 spell:27 cast:14 crit:18|dmg:80 spell:24 cast:12 crit:16|dmg:80 spell:24 cast:12|dmg:90 spell:27" {
		t.Errorf("searches = %q", q)
	}
	if s.Listings != 3 || s.Total != 6 || s.Estimate != (Amount{Value: 5, Unit: UnitDivine}) {
		t.Errorf("source %+v", s)
	}
}

// Before every ladder search the ladder waits for the search limiter up to
// MaxLadderWait, saying so in an interim update; a longer wait ends the
// ladder. The near search prices and matched more than was fetched: the same
// search at 90 % follows (no wait).
func TestRunLadderWaitsForLimiter(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	exact := n(2, div(4))
	exact.restrict = 4
	near := n(5, div(6))
	near.total = 50
	ls := newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": exact, nearKey: near})
	res, s, ups := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 3 || q[1] != nearKey || q[2] != anyBaseKey {
		t.Errorf("searches = %q", q)
	}
	if ls.clock.total() != 4*time.Second {
		t.Errorf("slept %s, want 4s", ls.clock.total())
	}
	waited := false
	for _, u := range ups {
		if u.Source.Pending && strings.HasSuffix(u.Source.Note, "waiting 4 s for the trade rate limit…") {
			waited = true
		}
	}
	if !waited {
		t.Errorf("updates = %+v, want a waiting note", ups)
	}
	if res.Headline != (Amount{Value: 6, Unit: UnitDivine}) || !hasPrefixNote(s, nearNote) {
		t.Errorf("headline %v, source %+v", res.Headline, s)
	}

	// A wait beyond MaxLadderWait: no sleep, priced from what was found.
	exact.restrict = int(MaxLadderWait/time.Second) + 20
	ls = newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": exact, nearKey: n(5, div(6))})
	res, s, _ = ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 1 || ls.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if res.Headline != (Amount{Value: 4, Unit: UnitDivine}) || !strings.Contains(s.Note, "closer search skipped (rate limit)") || s.Err != nil {
		t.Errorf("headline %v, source %+v", res.Headline, s)
	}
}

// restrictSearch makes ls's search limiter need d before the next search.
func restrictSearch(ls *ladderSetup, d time.Duration) {
	h := http.Header{"Retry-After": {strconv.Itoa(int(d / time.Second))}}
	trade.NewLimiter(ls.dir, ls.clock).Observe(trade.Ticket{Policy: trade.PolicySearch}, h, http.StatusTooManyRequests)
}

// The exact search waits for the search limiter like the ladder's first
// searches: up to MaxLadderWait, saying so in an interim update; a longer
// wait keeps the rate-limit error.
func TestRunExactWaitsForLimiter(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	answers := map[string]searchAnswer{"T dmg:90 spell:27 fire:27": n(5, div(3))}

	ls := newLadderSetup(t, answers)
	restrictSearch(ls, 6*time.Second)
	res, s, ups := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 2 || q[1] != nearKey || ls.clock.total() != 6*time.Second {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if s.Err != nil || res.Headline != (Amount{Value: 3, Unit: UnitDivine}) {
		t.Errorf("headline %v, source %+v", res.Headline, s)
	}
	waited := false
	for _, u := range ups {
		if u.Source.Pending && u.Source.Note == "waiting 6 s for the trade rate limit…" && u.Source.URL != "" {
			waited = true
		}
	}
	if !waited {
		t.Errorf("updates = %+v, want a waiting note", ups)
	}

	// 11 s: no sleep, the rate-limit error as before.
	ls = newLadderSetup(t, answers)
	restrictSearch(ls, 11*time.Second)
	_, s, _ = ls.run(t, context.Background(), item, m)
	var rl *trade.RateLimitError
	if q := ls.queries(); len(q) != 0 || ls.clock.total() != 0 || !errors.As(s.Err, &rl) || s.Note != "rate limited, retry in 11s" {
		t.Errorf("searches = %q, slept %s, source %+v", q, ls.clock.total(), s)
	}
}

// A wait that would leave less than ladderRequestMargin before the check's
// deadline is not made: the ladder ends with the skip note; the exact search
// fails as before.
func TestRunWaitRespectsDeadline(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	exact, near := n(2, div(4)), n(1, div(5))
	exact.restrict, near.restrict = 9, 9
	ls := newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": exact, nearKey: near})
	ls.opts.Timeout = 15 * time.Second
	_, s, _ := ls.run(t, context.Background(), item, m)
	// The near search waits 9 s; the core would wait 9 s more with 6 s left.
	if q := ls.queries(); len(q) != 2 || ls.clock.total() != 9*time.Second {
		t.Errorf("searches = %q, slept %s", q, ls.clock.total())
	}
	if !strings.Contains(s.Note, "closer search skipped (rate limit)") || s.Estimate != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("source %+v", s)
	}

	// The exact search: a 4 s wait with 5 s left is not made.
	ls = newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": n(5, div(3))})
	ls.opts.Timeout = 5 * time.Second
	restrictSearch(ls, 4*time.Second)
	_, s, _ = ls.run(t, context.Background(), item, m)
	var rl *trade.RateLimitError
	if q := ls.queries(); len(q) != 0 || ls.clock.total() != 0 || !errors.As(s.Err, &rl) {
		t.Errorf("searches = %q, slept %s, source %+v", q, ls.clock.total(), s)
	}
}

// The final trade update is delivered when the check's context is already
// done but the channel has room (a select would drop it half the time).
func TestRunFinalUpdateAfterDeadline(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	deps := ls.api.deps(t, ls.dir)
	deps.Stats, deps.Clock = m, ls.clock
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i := range 50 {
		ch := make(chan Update, 16)
		Run(ctx, item, ls.opts, deps, ch)
		close(ch)
		final := false
		for u := range ch {
			if u.Source.Source == SourceTrade && !u.Source.Pending {
				final = true
			}
		}
		if !final {
			t.Fatalf("run %d: no final trade update", i+1)
		}
	}
}

// Cancelling the check while the ladder waits ends it at once.
func TestRunLadderCancelledWhileWaiting(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	exact := n(0, div(1))
	exact.restrict = 4
	ls := newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 fire:27": exact})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ls.clock.onSleep = cancel
	_, s, _ := ls.run(t, ctx, item, m)
	if ctx.Err() == nil {
		t.Fatal("the ladder never waited")
	}
	// No search after the wait, not even one that fails: only the exact one
	// was tried.
	if q := ls.queries(); len(q) != 1 || strings.Join(s.Tried, "|") != "exact: 0 listings" {
		t.Errorf("searches = %q, tried = %q", q, s.Tried)
	}
}

// At most MaxFallbackSearches searches go out after the exact one; a cached
// result costs no budget and needs no wait.
func TestRunBudget(t *testing.T) {
	// Nothing ever prices: exact, near, two short, core, loose.
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:3", "fire:4")
	ls := newLadderSetup(t, nil)
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 1+MaxFallbackSearches || q[len(q)-1] != "dmg:80" {
		t.Errorf("searches = %q", q)
	}

	// Seven stats; near and the searches one and two stats short find
	// nothing, every addition to the core prices: the budget ends the
	// tightening after one.
	item, m = ladderHelmet(t, "dmg:1", "spell:1", "cast:2", "crit:2", "mregen:3", "attack:3", "fire:4")
	answers := map[string]searchAnswer{}
	keys := []string{"dmg:90", "spell:27", "cast:14", "crit:18", "attack:9", "res:27", "mregen:18"} // the minor one last
	for k := 2; k <= 4; k++ {
		answers[strings.Join(keys[:k], " ")] = n(20, div(float64(k)))
	}
	ls = newLadderSetup(t, answers)
	_, s, _ := ls.run(t, context.Background(), item, m)
	// The short searches drop the fewest units first: the minor Mana
	// Regeneration (0.35), then the resistance total (0.55).
	if q := ls.queries(); len(q) != 1+MaxFallbackSearches || q[2] != "dmg:80 spell:24 cast:12 crit:16 attack:8 res:24" ||
		q[3] != "dmg:80 spell:24 cast:12 crit:16 attack:8" || q[len(q)-1] != strings.Join(keys[:3], " ") {
		t.Errorf("searches = %q", q)
	}
	if s.Estimate != (Amount{Value: 3, Unit: UnitDivine}) {
		t.Errorf("source %+v", s)
	}

	// Again on the same cache with the search limiter restricted for a
	// minute: the cached searches run without waiting and without budget;
	// the next one would wait longer than MaxLadderWait, so tightening stops
	// there.
	again := newLadderSetup(t, answers)
	again.dir, again.clock = ls.dir, ls.clock
	trade.NewLimiter(again.dir, again.clock).Observe(trade.Ticket{Policy: trade.PolicySearch}, http.Header{"Retry-After": {"60"}}, http.StatusTooManyRequests)
	_, s, _ = again.run(t, context.Background(), item, m)
	if q := again.queries(); len(q) != 0 || again.clock.total() != 0 {
		t.Errorf("searches = %q, slept %s", q, again.clock.total())
	}
	if s.Estimate != (Amount{Value: 3, Unit: UnitDivine}) || len(s.Tried) != 1+MaxFallbackSearches {
		t.Errorf("source %+v", s)
	}
}

// Nothing prices: the attempt with the most listings, low confidence, a
// warning; none with a listing: no instant-buyout listings.
func TestRunThin(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"T dmg:90 spell:27 cast:14": n(1, div(9)),
		"dmg:90 spell:27":           n(2, div(6)),
		"dmg:80":                    n(1, div(2)),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if s.Listings != 2 || s.Estimate != (Amount{Value: 6, Unit: UnitDivine}) || s.Confidence != ConfidenceLow ||
		s.URL != trade.SearchURL(testLeague, "S3") || !hasWarning(res, "only 2 comparable listings found") {
		t.Errorf("warnings %q, source %+v", res.Warnings, s)
	}

	ls = newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 cast:14": n(1, div(9))})
	res, s, _ = ls.run(t, context.Background(), item, m)
	if s.Listings != 1 || !hasWarning(res, "only 1 comparable listing found") || s.URL != trade.SearchURL(testLeague, "S1") {
		t.Errorf("warnings %q, source %+v", res.Warnings, s)
	}
}

// Ladder listings that price nothing (all in unknown currencies): no "priced
// from …" warning, since nothing was priced.
func TestRunLadderNoEstimateNoFloorWarning(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	odd := n(3, trade.Price{Type: "~b/o", Amount: 1, Currency: "no-such-orb"})
	for _, key := range []string{"dmg:90 spell:27", "dmg:80"} { // a drop search, the loose one
		ls := newLadderSetup(t, map[string]searchAnswer{key: odd})
		res, s, _ := ls.run(t, context.Background(), item, m)
		if !s.Estimate.IsZero() || len(s.Entries) != 3 {
			t.Errorf("%s: source %+v", key, s)
		}
		for _, w := range res.Warnings {
			if strings.Contains(w, "priced from") {
				t.Errorf("%s: warnings = %q", key, res.Warnings)
			}
		}
	}
}

func TestRunNothing(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, nil)
	res, s, _ := ls.run(t, context.Background(), item, m)
	if s.Note != noInstantNote || s.URL != trade.SearchURL(testLeague, "S1") || !s.Estimate.IsZero() || len(s.Tried) != 4 {
		t.Errorf("source %+v", s)
	}
	for _, w := range res.Warnings {
		if strings.Contains(w, "comparable") {
			t.Errorf("warnings = %q", res.Warnings)
		}
	}
}

// A ladder search that fails: a note, and the ladder goes on; a failed
// search never makes a later one unsendable.
func TestRunFallbackSearchFails(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		nearKey:           {status: http.StatusBadRequest},
		"dmg:90 spell:27": n(10, div(5)),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	if s.Err != nil || res.Headline != (Amount{Value: 5, Unit: UnitDivine}) || !strings.Contains(s.Note, "closer search: query rejected: Invalid query") {
		t.Errorf("headline %v, source %+v", res.Headline, s)
	}
	if len(ls.queries()) != 4 { // exact, near, core, + the third stat
		t.Errorf("searches = %q", ls.queries())
	}
}

// The exact matches are summarised when a ladder search priced the item.
func TestRunExactMatchesNote(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"T dmg:90 spell:27 cast:14": n(1, div(5)),
		"dmg:90 spell:27":           n(6, div(3)),
	})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if !strings.Contains(s.Note, "; exact match: 1 at ~5 divine") || !hasPrefixNote(s, "closest listings lack ") {
		t.Errorf("note = %q", s.Note)
	}
}

// Interim updates: what was tried while searching, then the priced search's
// estimate while refining, then the final result.
func TestRunInterimUpdates(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "fire:4")
	lb := ladderLabels(t, item, m)
	ls := newLadderSetup(t, map[string]searchAnswer{
		"dmg:90 spell:27":        n(10, div(5)),
		"dmg:90 spell:27 res:27": n(1, div(9)),
	})
	_, _, ups := ls.run(t, context.Background(), item, m)
	var trade []SourceResult
	for _, u := range ups {
		if u.Source.Source == SourceTrade {
			trade = append(trade, u.Source)
		}
	}
	if len(trade) != 5 {
		t.Fatalf("trade updates = %+v", trade)
	}
	if !trade[0].Pending || trade[0].Note != "exact: 0 listings — searching…" || !trade[0].Estimate.IsZero() {
		t.Errorf("update 1 = %+v", trade[0])
	}
	if !trade[1].Pending || trade[1].Note != "exact: 0 listings; near: 0 listings — searching…" {
		t.Errorf("update 2 = %+v", trade[1])
	}
	if !trade[2].Pending || trade[2].Note != "exact: 0 listings; near: 0 listings; without "+lb[3]+": 0 listings — searching…" {
		t.Errorf("update 3 = %+v", trade[2])
	}
	if !trade[3].Pending || trade[3].Note != "refining…" || trade[3].Estimate != (Amount{Value: 5, Unit: UnitDivine}) || trade[3].Listings != 5 || trade[3].Total != 10 {
		t.Errorf("update 4 = %+v", trade[3])
	}
	if trade[4].Pending || trade[4].Estimate != (Amount{Value: 5, Unit: UnitDivine}) || len(trade[4].Tried) != 5 {
		t.Errorf("final = %+v", trade[4])
	}
}

// drop is at most medium; at most low when more than half the stats are
// dropped or a dropped stat is valuable.
func TestRunConfidenceCaps(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:4")
	ls := newLadderSetup(t, map[string]searchAnswer{"dmg:80 spell:24 cast:12": n(20, div(6))})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if s.Confidence != ConfidenceMedium || s.Estimate.Value != 6 {
		t.Errorf("one of four dropped: %+v", s)
	}

	item, m = ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "crit:3", "fire:4")
	ls = newLadderSetup(t, map[string]searchAnswer{"dmg:90 spell:27": n(20, div(5))})
	_, s, _ = ls.run(t, context.Background(), item, m)
	if s.Confidence != ConfidenceLow || s.Estimate.Value != 5 {
		t.Errorf("three of five dropped: %+v", s)
	}

	// A valuable stat dropped caps at low: a T7 Spirit has the fewest units
	// (1.5 × 0.25), so the search one stat short drops it.
	item, m = ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "spirit:7")
	ls = newLadderSetup(t, map[string]searchAnswer{"dmg:80 spell:24 cast:12": n(20, div(6))})
	_, s, _ = ls.run(t, context.Background(), item, m)
	if s.Confidence != ConfidenceLow || s.Estimate.Value != 6 || !strings.Contains(s.Note, "Spirit") {
		t.Errorf("valuable dropped: %+v", s)
	}
}

// Show at most three labels followed by "and n more".
func TestRunManyLabels(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:1", "cast:2", "crit:2", "mregen:3", "attack:3", "fire:4")
	lb := ladderLabels(t, item, m)
	ls := newLadderSetup(t, map[string]searchAnswer{"dmg:90 spell:27": n(20, div(5))})
	res, s, _ := ls.run(t, context.Background(), item, m)
	list := lb[2] + ", " + lb[3] + ", " + lb[4] + " and 2 more"
	if !hasPrefixNote(s, "closest listings lack "+list) {
		t.Errorf("note = %q, want it to start with %q", s.Note, list)
	}
	if !hasWarning(res, "no listing has all your stats: priced from ones without "+list+" — treat it as a floor") {
		t.Errorf("warnings = %q", res.Warnings)
	}
	if s.Confidence != ConfidenceLow {
		t.Errorf("confidence = %s", s.Confidence)
	}
}

// Excluded listings are dropped before anything else: the exact search with
// one of three excluded does not price.
func TestRunExcludeItems(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3")
	ls := newLadderSetup(t, map[string]searchAnswer{
		"T dmg:90 spell:27 cast:14": n(3, div(5)),
		"dmg:90 spell:27":           n(10, div(4)),
	})
	ls.opts.ExcludeItems = []string{"L00101"}
	_, s, _ := ls.run(t, context.Background(), item, m)
	if len(s.Tried) < 2 || s.Tried[0] != "exact: 2 listings (1 excluded), ~5 divine" {
		t.Errorf("tried = %q", s.Tried)
	}
	if s.Estimate != (Amount{Value: 4, Unit: UnitDivine}) {
		t.Errorf("source %+v", s)
	}
	// Without the exclusion the exact search prices.
	ls = newLadderSetup(t, map[string]searchAnswer{"T dmg:90 spell:27 cast:14": n(3, div(5))})
	_, s, _ = ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 2 || q[1] != "dmg:80 spell:24 cast:12" || s.Estimate != (Amount{Value: 5, Unit: UnitDivine}) {
		t.Errorf("searches %q, source %+v", ls.queries(), s)
	}
}

// The core keeps the one valuable stat and tightening adds each minor in order.
// Dropping both minors together would duplicate the core search.
func TestRunCoreSkipsMinors(t *testing.T) {
	item, m := ladderHelmet(t, "acc:1", "rar:2", "lph:1")
	p := trade.BuildQueryWith(item, m, fakeLookup{}, nil)
	var minor []bool
	for _, s := range p.Ladder.Stats() {
		minor = append(minor, s.Minor)
	}
	if lb := ladderLabels(t, item, m); len(lb) != 3 || lb[0] != ladderMods["rar"].text || !reflect.DeepEqual(minor, []bool{false, true, true}) {
		t.Fatalf("ladder stats %q, minor %v", lb, minor)
	}
	ls := newLadderSetup(t, map[string]searchAnswer{
		"rar:16 acc:80":       n(10, div(6)), // never asked
		"rar:18":              n(20, div(5)),
		"rar:18 acc:90":       n(10, div(6)),
		"rar:18 acc:90 lph:5": n(2, div(9)), // inside the empty near search: never asked
		"rar:18 lph:5":        n(20, div(1)),
	})
	res, s, _ := ls.run(t, context.Background(), item, m)
	// The core (the top stat alone) prices; tightening adds Accuracy, then
	// Life per Hit would be inside the empty near search.
	want := []string{"T rar:18 acc:90 lph:5", "rar:16 acc:80 lph:4", "rar:18", "rar:18 acc:90"}
	if q := ls.queries(); strings.Join(q, "|") != strings.Join(want, "|") {
		t.Errorf("searches =\n%q\nwant\n%q", q, want)
	}
	if res.Headline != (Amount{Value: 6, Unit: UnitDivine}) || s.Listings != 5 {
		t.Errorf("headline %v, source %+v", res.Headline, s)
	}

	// The core with Accuracy finds nothing: tightening tries Life per Hit.
	delete(ls.answers, "rar:18 acc:90")
	ls = newLadderSetup(t, ls.answers)
	ls.run(t, context.Background(), item, m)
	want = []string{"T rar:18 acc:90 lph:5", "rar:16 acc:80 lph:4", "rar:18", "rar:18 acc:90", "rar:18 lph:5"}
	if q := ls.queries(); strings.Join(q, "|") != strings.Join(want, "|") {
		t.Errorf("searches =\n%q\nwant\n%q", q, want)
	}

	// Only minor stats: the core is the first one; adding the second is
	// inside the empty near search.
	item, m = ladderHelmet(t, "acc:1", "lph:1")
	ls = newLadderSetup(t, map[string]searchAnswer{"acc:90": n(20, div(2))})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); strings.Join(q, "|") != "T acc:90 lph:5|acc:80 lph:4|acc:90" {
		t.Errorf("only minors: searches %q", q)
	}
}
