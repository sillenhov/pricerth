package price

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// ---- widening a thin pool for craft values ----

// widenNames are the stats of the Widen tests' helmet: five, so its ladder
// has the near search and the searches without the one and the two stats
// that add least.
var widenNames = []string{"dmg:1", "spell:2", "cast:3", "crit:4", "rar:5"}

// widenCase is a check of the helmet with the fake trade site answering by
// ladder key, and the keys and stats of its ladder.
type widenCase struct {
	ls                  *ladderSetup
	item                *parser.Item
	m                   fakeMatcher
	exact, near, w1, w2 string   // the searches' ladder keys
	all, less1, less2   []string // the stats (short names) of near, w1 and w2
	w1Label, w2Label    string   // the Tried labels of w1 and w2
	res                 *Result
	before              int // the searches the check sent
	deps                Deps
	waits               []time.Duration
	waitMu              sync.Mutex
	nearLabel           string
}

// newWidenCase builds the case; answers gives the fake site's answers (by
// the case's keys). The check runs at once.
func newWidenCase(t *testing.T, answers func(c *widenCase) map[string]searchAnswer) *widenCase {
	t.Helper()
	c := &widenCase{}
	c.item, c.m = ladderHelmet(t, widenNames...)
	plan := trade.BuildQueryWith(c.item, c.m, fakeLookup{}, nil)
	l := plan.Ladder
	stats := l.Stats()
	drop := dropOrder(stats)
	if len(stats) != 5 || coreSize(stats, false) != 2 {
		t.Fatalf("ladder stats %+v", stats)
	}
	w1, w2 := l.NearWithout(drop[:1]), l.NearWithout(drop[:2])
	c.exact, c.near = ladderKey(plan.Search.Query), ladderKey(l.Near().Search.Query)
	c.w1, c.w2 = ladderKey(w1.Search.Query), ladderKey(w2.Search.Query)
	c.w1Label, c.w2Label, c.nearLabel = ladderWhat(w1), ladderWhat(w2), ladderWhat(l.Near())
	names := func(key string) []string { // the short names a key's stats have
		var out []string
		for _, part := range strings.Fields(key) {
			if name, _, ok := strings.Cut(part, ":"); ok && ladderMods[name].text != "" {
				out = append(out, name)
			}
		}
		return out
	}
	c.all, c.less1, c.less2 = names(c.near), names(c.w1), names(c.w2)
	if len(c.all) != 5 || len(c.less1) != 4 || len(c.less2) != 3 {
		t.Fatalf("keys %q %q %q", c.near, c.w1, c.w2)
	}
	c.ls = newLadderSetup(t, answers(c))
	c.res, _, _ = c.ls.run(t, context.Background(), c.item, c.m)
	c.before = len(c.ls.queries())
	c.deps = c.ls.api.deps(t, c.ls.dir)
	c.deps.Stats, c.deps.Clock = c.m, c.ls.clock
	return c
}

// revaluer is a Revaluer on the case's result, as the craft advisor makes it.
func (c *widenCase) revaluer(t *testing.T) *Revaluer {
	t.Helper()
	rv, err := NewRevaluer(context.Background(), c.res, c.ls.opts, c.deps)
	if err != nil {
		t.Fatal(err)
	}
	return rv
}

// widened are the searches sent after the check.
func (c *widenCase) widened() []string { return c.ls.queries()[c.before:] }

// wait records the waits Widen announces.
func (c *widenCase) wait(d time.Duration) {
	c.waitMu.Lock()
	c.waits = append(c.waits, d)
	c.waitMu.Unlock()
}

// withoutLine is it without the line whose text starts like the ladder mod
// name's.
func withoutLine(it *parser.Item, name string) *parser.Item {
	c := *it
	c.Mods = slices.DeleteFunc(slices.Clone(it.Mods), func(m parser.Mod) bool { return m.Text == ladderMods[name].text })
	return &c
}

// The live case (2026-12-16): the exact search finds nothing, the near
// search finds 10 listings all like the item, which price it, and the
// ladder stops. Ten such listings say nothing about what a stat is worth:
// no fitted slope. Widen sends the ladder's next search (without the stat
// that adds least; the check sent near), whose cheaper listings lack that
// stat; then the pool fits a slope, so it stops. V0 does not move; an
// annulment outcome is worth less than before.
func TestRevaluerWidenThinPool(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...)), c.w2: listed(12, div(0.5), ladderListed(c.less2...))}
	})
	if q := c.ls.queries(); !slices.Equal(q, []string{c.exact, c.near}) {
		t.Fatalf("the check's searches %q", q)
	}
	if !slices.Equal(c.res.LadderSent, []string{c.nearLabel}) {
		t.Errorf("LadderSent %q", c.res.LadderSent)
	}
	rv := c.revaluer(t)
	b0, n0, _, fit0, v0 := rv.Model()
	annul := withoutLine(c.item, "dmg")
	before := rv.Value(annul)
	if fit0 || n0 != 10 || b0 != SlopeThin || v0 <= 0 || before.Unpriced != "" {
		t.Fatalf("before: b %v, n %d, fitted %v, V0 %v; annulled %+v", b0, n0, fit0, v0, before)
	}
	added, tried, err := rv.Widen(context.Background(), c.wait)
	if err != nil || added != 12 || !slices.Equal(tried, []string{c.w1Label + ": 12 listings, 12 added"}) {
		t.Fatalf("Widen: added %d, tried %q, %v", added, tried, err)
	}
	if w := c.widened(); !slices.Equal(w, []string{c.w1}) {
		t.Errorf("Widen sent %q, want %q (one search was enough)", w, c.w1)
	}
	b1, n1, _, fit1, v1 := rv.Model()
	after := rv.Value(annul)
	if !fit1 || n1 < WidenBelow || b1 <= b0 || math.Float64bits(v1) != math.Float64bits(v0) {
		t.Errorf("after: b %v (before %v), n %d, fitted %v, V0 %v (before %v)", b1, b0, n1, fit1, v1, v0)
	}
	if self := rv.Value(c.item); self.Divine != v0 || self.Unpriced != "" {
		t.Errorf("the item after widening: %+v, V0 %v", self, v0)
	}
	if after.Unpriced != "" || after.Divine >= before.Divine {
		t.Errorf("annulled: %v after, %v before", after.Divine, before.Divine)
	}
	if c.res.Headline.Value != 6 || len(c.res.Compared) != 10 {
		t.Errorf("the Result changed: %v, %d compared", c.res.Headline, len(c.res.Compared))
	}
	// A second Widen: the pool is no longer thin; nothing is sent.
	if added, tried, err := rv.Widen(context.Background(), c.wait); added != 0 || tried != nil || err != nil || len(c.widened()) != 1 {
		t.Errorf("second Widen: %d, %q, %v; sent %q", added, tried, err, c.widened())
	}
}

// A pool with WidenBelow compared listings or more and a fitted slope is
// not widened: nothing is sent.
func TestRevaluerWidenNotThin(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.exact: join(listed(8, div(6), ladderListed(c.all...)), listed(8, div(2), ladderListed(c.less1...)))}
	})
	rv := c.revaluer(t)
	if _, n, _, fit, _ := rv.Model(); !fit || n < WidenBelow {
		t.Fatalf("model: n %d, fitted %v", n, fit)
	}
	sent := c.ls.api.count("search")
	if added, tried, err := rv.Widen(context.Background(), c.wait); added != 0 || tried != nil || err != nil || c.ls.api.count("search") != sent {
		t.Errorf("Widen: %d, %q, %v; %d searches sent", added, tried, err, c.ls.api.count("search")-sent)
	}
}

// The check sent every search Widen could: nothing is sent, though the pool
// is thin.
func TestRevaluerWidenAllSent(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		one := listed(1, div(2), ladderListed(c.all...))
		return map[string]searchAnswer{c.near: one, c.w1: listed(1, div(1), ladderListed(c.less1...)), c.w2: listed(1, div(1), ladderListed(c.less2...))}
	})
	for _, k := range []string{c.near, c.w1, c.w2} {
		if !slices.Contains(c.ls.queries(), k) {
			t.Fatalf("the check did not send %q: %q", k, c.ls.queries())
		}
	}
	rv := c.revaluer(t)
	if _, n, _, _, _ := rv.Model(); n >= WidenBelow {
		t.Fatalf("not thin: n %d", n)
	}
	if added, tried, err := rv.Widen(context.Background(), c.wait); added != 0 || tried != nil || err != nil || len(c.widened()) != 0 {
		t.Errorf("Widen: %d, %q, %v; sent %q", added, tried, err, c.widened())
	}
}

// The check did not send the near search (the exact search priced, and the
// limiter was restricted for 5 s): Widen sends the ladder's next searches in
// its order, near first, after announcing the wait; it stops after
// MaxWidenSearches though the pool is still thin.
func TestRevaluerWidenOrderAndLimit(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		exact := listed(4, div(5), ladderListed(c.all...))
		exact.restrict = 5
		return map[string]searchAnswer{c.exact: exact, c.near: listed(3, div(4), ladderListed(c.all...)),
			c.w1: listed(2, div(2), ladderListed(c.less1...)), c.w2: listed(2, div(1), ladderListed(c.less2...))}
	})
	if q := c.ls.queries(); !slices.Equal(q, []string{c.exact}) || len(c.res.LadderSent) != 0 || c.res.LadderSent == nil {
		t.Fatalf("the check's searches %q, LadderSent %#v", q, c.res.LadderSent)
	}
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	want := []string{c.nearLabel + ": 3 listings, 3 added", c.w1Label + ": 2 listings, 2 added"}
	if err != nil || added != 5 || !slices.Equal(tried, want) {
		t.Errorf("Widen: added %d, tried %q, %v; want %q", added, tried, err, want)
	}
	if w := c.widened(); !slices.Equal(w, []string{c.near, c.w1}) {
		t.Errorf("sent %q, want near then w1", w)
	}
	if len(c.waits) != 1 || c.waits[0] <= 0 || c.waits[0] > MaxLadderWait {
		t.Errorf("waits announced %v", c.waits)
	}
	if _, n, _, _, _ := rv.Model(); n != 9 {
		t.Errorf("n %d, want 9", n)
	}
}

// A search that would wait longer than MaxLadderWait is not sent: Widen returns nothing and no
// error, the model unchanged; the search is listed as not sent, with the wait.
func TestRevaluerWidenRateLimited(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		exact := listed(4, div(5), ladderListed(c.all...))
		exact.restrict = int(MaxLadderWait/time.Second) + 20
		return map[string]searchAnswer{c.exact: exact, c.near: listed(9, div(4), ladderListed(c.all...))}
	})
	rv := c.revaluer(t)
	b0, n0, f0, h0, v0 := rv.Model()
	added, tried, err := rv.Widen(context.Background(), c.wait)
	want := []string{c.nearLabel + ": not sent: rate limit, 30 s"}
	if added != 0 || !slices.Equal(tried, want) || err != nil || len(c.widened()) != 0 || len(c.waits) != 0 {
		t.Errorf("Widen: %d, %q (want %q), %v; sent %q, waits %v", added, tried, want, err, c.widened(), c.waits)
	}
	if b, n, f, h, v := rv.Model(); b != b0 || n != n0 || f != f0 || h != h0 || v != v0 {
		t.Errorf("the model moved: %v %d %v %v %v", b, n, f, h, v)
	}
}

// A search that fails after another added listings: the added ones stay, no error. A first
// search that fails: Widen goes on to the next; with that one failing too (the bound reached),
// nothing was added: the error, the pool unchanged.
func TestRevaluerWidenFailures(t *testing.T) {
	answers := func(nearFails bool) func(c *widenCase) map[string]searchAnswer {
		return func(c *widenCase) map[string]searchAnswer {
			exact := listed(4, div(5), ladderListed(c.all...))
			exact.restrict = 5
			near := listed(3, div(4), ladderListed(c.all...))
			if nearFails {
				near = searchAnswer{status: http.StatusBadRequest}
			}
			return map[string]searchAnswer{c.exact: exact, c.near: near, c.w1: {status: http.StatusBadRequest}}
		}
	}
	c := newWidenCase(t, answers(false))
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	if err != nil || added != 3 || len(tried) != 2 || !strings.HasPrefix(tried[1], c.w1Label+": failed: ") {
		t.Errorf("second search failed: added %d, tried %q, %v", added, tried, err)
	}
	if _, n, _, _, _ := rv.Model(); n != 7 {
		t.Errorf("n %d, want 7", n)
	}

	c = newWidenCase(t, answers(true))
	rv = c.revaluer(t)
	b0, n0, _, _, v0 := rv.Model()
	added, tried, err = rv.Widen(context.Background(), c.wait)
	if err == nil || added != 0 || len(tried) != 2 || !strings.HasPrefix(tried[0], c.nearLabel+": failed: ") ||
		!strings.HasPrefix(tried[1], c.w1Label+": failed: ") {
		t.Errorf("both searches failed: added %d, tried %q, %v", added, tried, err)
	}
	if b, n, _, _, v := rv.Model(); b != b0 || n != n0 || v != v0 || len(c.widened()) != 2 {
		t.Errorf("after a failed first search: b %v, n %d, V0 %v; sent %q", b, n, v, c.widened())
	}
}

// Listings already in the pool (by id) and Options.ExcludeItems are not
// added; added counts the new ones only.
func TestRevaluerWidenDuplicatesAndExcluded(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		near := listed(4, div(6), ladderListed(c.all...))
		near.ids = []string{"A", "B", "C", "D"}
		w1 := listed(5, div(1), ladderListed(c.less1...))
		w1.ids = []string{"A", "B", "E", "X", "F"} // A, B in the pool; X excluded
		return map[string]searchAnswer{c.near: near, c.w1: w1, c.w2: listed(1, div(1), ladderListed(c.less2...))}
	})
	c.ls.opts.ExcludeItems = []string{"X"}
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	if err != nil || added != 3 || !slices.Equal(tried, []string{c.w1Label + ": 4 listings, 2 added", c.w2Label + ": 1 listing, 1 added"}) {
		t.Errorf("Widen: added %d, tried %q, %v", added, tried, err)
	}
	ids := map[string]int{}
	for _, l := range rv.pool {
		ids[l.ID]++
	}
	if ids["A"] != 1 || ids["B"] != 1 || ids["X"] != 0 || ids["E"] != 1 || ids["F"] != 1 {
		t.Errorf("pool ids %v", ids)
	}
}

// A Result from before this round has no LadderSent: its Tried lines name
// the searches the check sent.
func TestRevaluerWidenFromTried(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	c.res.LadderSent = nil
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	if err != nil || added != 12 || !slices.Equal(tried, []string{c.w1Label + ": 12 listings, 12 added"}) || !slices.Equal(c.widened(), []string{c.w1}) {
		t.Errorf("added %d, tried %q, sent %q (%v); want only w1: near is in the Tried lines", added, tried, c.widened(), err)
	}
}

// The check's Result carries the searches the ladder sent and the time its
// estimate was made at, through a JSON round trip and when its searches
// come from the result cache (a second check of the same item); Widen on
// either sends only the search the check did not.
func TestRunCarriesLadderAndEstimateTime(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)), c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	if !slices.Equal(c.res.LadderSent, []string{c.nearLabel}) || !c.res.EstimatedAt.Equal(c.ls.clock.Now()) {
		t.Errorf("LadderSent %q, EstimatedAt %v (clock %v)", c.res.LadderSent, c.res.EstimatedAt, c.ls.clock.Now())
	}
	b, err := json.Marshal(c.res)
	if err != nil {
		t.Fatal(err)
	}
	var back Result
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(back.LadderSent, c.res.LadderSent) || !back.EstimatedAt.Equal(c.res.EstimatedAt) {
		t.Errorf("round trip: LadderSent %q, EstimatedAt %v", back.LadderSent, back.EstimatedAt)
	}
	sent := c.ls.api.count("search")
	again, _, _ := c.ls.run(t, context.Background(), c.item, c.m)
	if c.ls.api.count("search") != sent || !slices.Equal(again.LadderSent, c.res.LadderSent) {
		t.Errorf("from the result cache: %d searches sent, LadderSent %q", c.ls.api.count("search")-sent, again.LadderSent)
	}
	for name, res := range map[string]*Result{"round trip": &back, "from the cache": again} {
		rv, err := NewRevaluer(context.Background(), res, c.ls.opts, c.deps)
		if err != nil {
			t.Fatal(err)
		}
		_, tried, err := rv.Widen(context.Background(), c.wait)
		if err != nil || !slices.Equal(tried, []string{c.w1Label + ": 12 listings, 12 added"}) {
			t.Errorf("%s: Widen tried %q, %v", name, tried, err)
		}
	}
}

// Widen concurrently with Value and Model (-race): every value is finite
// and V0 never moves.
func TestRevaluerWidenConcurrent(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	rv := c.revaluer(t)
	_, _, _, _, v0 := rv.Model()
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				name, _, _ := strings.Cut(widenNames[(i+j)%len(widenNames)], ":")
				it := withoutLine(c.item, name)
				if v := rv.Value(it); v.Unpriced != "" || !(v.Divine > 0) || math.IsInf(v.Divine, 0) {
					t.Errorf("value %+v", v)
				}
				if _, _, _, _, v := rv.Model(); v != v0 {
					t.Errorf("V0 %v, was %v", v, v0)
				}
			}
		}()
	}
	if _, _, err := rv.Widen(context.Background(), nil); err != nil {
		t.Error(err)
	}
	wg.Wait()
}

// The recorded ring (skull_whorl: 51 listings from three searches of a
// tuning run) made thin as the live check of 2026-12-16 was: checked 15 min
// before the recording, only 9 listings of its tightest recorded search
// (without the resistance total) were listed; the check sent near, which
// found them (the live check: 10). Widen's searches are answered from the recorded listings
// listed by then, through the result cache (nothing sent): the ladder's
// search without the mana by the recorded search without the mana and the
// resistance total (the nearest recorded search that drops the mana), the
// next by the widest one. Logged: the model before, after and on the whole
// recorded pool; an annulment outcome (the mana line removed) before and
// after.
func TestRevaluerWidenRecordedRing(t *testing.T) {
	full := loadPoolCase(t, "skull_whorl")
	ring := recordedRingWiden(t)
	rv := ring.rv
	b0, n0, f0, h0, v0 := rv.Model()
	before := rv.Value(withoutMod(ring.item, ring.mana))
	added, tried, err := rv.Widen(context.Background(), nil)
	if err != nil || added == 0 {
		t.Fatalf("Widen: %d, %q, %v", added, tried, err)
	}
	b1, n1, f1, h1, v1 := rv.Model()
	after := rv.Value(withoutMod(ring.item, ring.mana))
	bf, nf, ff, hf, vf := full.rv.Model()
	t.Logf("thin (%d listings): b %.3f, n %d, fitted %.3f (%v), V0 %.4f; without the mana %.3f [%.3f, %.3f]",
		len(ring.thin), b0, n0, f0, h0, v0, before.Divine, before.Low, before.High)
	t.Logf("widened %q: b %.3f, n %d, fitted %.3f (%v), V0 %.4f; without the mana %.3f [%.3f, %.3f]",
		tried, b1, n1, f1, h1, v1, after.Divine, after.Low, after.High)
	t.Logf("whole recorded pool: b %.3f, n %d, fitted %.3f (%v), V0 %.4f", bf, nf, ff, hf, vf)
	if v1 != v0 || n1 < WidenBelow || !h1 || b1 <= b0 || after.Divine >= before.Divine || len(ring.thin) >= WidenBelow {
		t.Errorf("thin %d: b %v n %d fitted %v; after b %v n %d fitted %v; V0 %v → %v; without the mana %v → %v",
			len(ring.thin), b0, n0, h0, b1, n1, h1, v0, v1, before.Divine, after.Divine)
	}
}

// ringLookup is fakeLookup with the game's item class categories (the
// recorded ring is searched as a ring).
type ringLookup struct{ fakeLookup }

func (ringLookup) Category(class string) string { return gamedata.ClassCategory(class) }

// recordedRing is the thin recorded ring of TestRevaluerWidenRecordedRing.
type recordedRing struct {
	rv   *Revaluer
	item *parser.Item
	thin []Listing // the check's pool
	mana int       // the index of its mana line
}

// recordedRingWiden makes the thin ring: the Revaluer on the listings of
// the recorded pool's tightest search listed 15 min before the recording,
// estimated then, the near search sent (LadderSent); the result cache
// (real time) holds the recorded listings listed by then of the search without the
// mana and the resistance total for the ladder's search without the mana,
// and of the widest search for the one without the two that add least
// (each listing in divine at its recorded value).
func recordedRingWiden(t *testing.T) recordedRing {
	t.Helper()
	at := poolNow.Add(-15 * time.Minute)
	rules := modvalue.Default()
	path := filepath.Join("testdata", "pools", "skull_whorl.json")
	class, mine, ls := loadPoolWith(t, path, rules)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f poolFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Listings) != len(ls) {
		t.Fatalf("%d listings in the file, %d loaded", len(f.Listings), len(ls))
	}
	bySearch := map[string][]Listing{}
	for i, l := range f.Listings { // loadPoolWith keeps the file's order
		if ls[i].ID != l.ID {
			t.Fatalf("listing %d: %s, loaded %s", i, l.ID, ls[i].ID)
		}
		if ls[i].Indexed.Before(at) {
			bySearch[l.Search] = append(bySearch[l.Search], ls[i])
		}
	}
	item, matcher := loadedPoolItem(class, mine)
	summary := mineSummaryWith(item, matcher, rules)
	ring := recordedRing{item: item, thin: slices.Clone(bySearch["without +83% total Elemental Resistance"]), mana: -1}
	for i := range ring.thin {
		c := compareIn(class, summary, ring.thin[i].Item)
		ring.thin[i].Cmp = &c
	}
	api := newFakeAPI(t)
	clock := &fakeClock{now: at}
	deps := api.deps(t, t.TempDir())
	deps.Stats, deps.GameLookup, deps.Mods, deps.Clock = matcher, ringLookup{}, rules, clock
	res := &Result{Item: item, League: testLeague, Mine: summary, Compared: ring.thin, LadderSent: []string{"near"}, EstimatedAt: at}
	if ring.rv, err = NewRevaluer(context.Background(), res, opts(), deps); err != nil {
		t.Fatal(err)
	}
	for i, m := range item.Mods {
		if m.Text == "+158 to maximum Mana" {
			ring.mana = i
		}
	}
	l := ring.rv.r.plan.Ladder
	if l == nil || ring.mana < 0 {
		t.Fatalf("no ladder (%v) or no mana line (%d)", l == nil, ring.mana)
	}
	drop := dropOrder(l.Stats())
	for k, search := range []string{"without +158 total maximum Mana, +83% total Elemental Resistance", "only 27% increased Rarity of Items found"} {
		fs := l.NearWithout(drop[:k+1])
		qr := &queryResult{Saved: time.Now(), QueryID: "recorded", Total: len(bySearch[search]), Fetched: len(bySearch[search])}
		for _, e := range bySearch[search] {
			qr.Listings = append(qr.Listings, listing{ID: e.ID, Amount: e.Divine, Currency: "divine", Indexed: e.Indexed, Item: e.Item})
		}
		ring.rv.r.cache.put(cacheKey("search", ring.rv.r.league, fs.Search), qr)
	}
	return ring
}

// The check's near search failed (HTTP 400); its ladder went on to w1, which priced. LadderSent
// holds w1, not near. Widen sends near again, which fails again, goes on to w2 and adds its
// listings: no error.
func TestRevaluerWidenAfterFailedSearch(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.exact: listed(1, div(6), ladderListed(c.all...)), c.near: {status: http.StatusBadRequest},
			c.w1: listed(4, div(2), ladderListed(c.less1...)), c.w2: listed(3, div(1), ladderListed(c.less2...))}
	})
	if !slices.Equal(c.res.LadderSent, []string{c.w1Label}) {
		t.Fatalf("LadderSent %q, want only %q", c.res.LadderSent, c.w1Label)
	}
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	if err != nil || added != 3 || len(tried) != 2 || !strings.HasPrefix(tried[0], c.nearLabel+": failed: ") ||
		tried[1] != c.w2Label+": 3 listings, 3 added" {
		t.Errorf("Widen: added %d, tried %q, %v", added, tried, err)
	}
	if w := c.widened(); !slices.Equal(w, []string{c.near, c.w2}) {
		t.Errorf("sent %q, want near then w2", w)
	}
}

// The Tried-line fallback takes the label up to the last ": N listing(s)" (a label may hold ":
// "), and leaves out failed lines and other sources.
func TestLadderSentFromTriedLines(t *testing.T) {
	res := &Result{Sources: []SourceResult{{Source: SourceTrade, Tried: []string{
		"exact: 0 listings",
		"near: 10 listings (2 excluded)",
		"without Grants Skill: Level 20 Despair: 12 listings, ~5 divine (used)",
		"without +158 total maximum Mana: failed: rate limited (retry in 5 s)",
		"only +40 to Spirit: 1 listing",
	}}, {Source: SourceNinja, Tried: []string{"near: 3 listings"}}}}
	want := []string{"exact", "near", "without Grants Skill: Level 20 Despair", "only +40 to Spirit"}
	if got := ladderSent(res); !slices.Equal(got, want) {
		t.Errorf("ladderSent %q, want %q", got, want)
	}
}

// advance moves the fake clock on by d.
func (c *widenCase) advance(d time.Duration) {
	c.ls.clock.mu.Lock()
	c.ls.clock.now = c.ls.clock.now.Add(d)
	c.ls.clock.mu.Unlock()
}

// Widen's own searches count as sent. The first Widen sends w1, whose answer restricts the
// limiter for 30 s: w2 is not sent and the pool stays thin. A second Widen 31 s later sends w2,
// not w1 again.
func TestRevaluerWidenSecondCallGoesOn(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		w1 := listed(1, div(1), ladderListed(c.less1...))
		w1.restrict = int(MaxLadderWait/time.Second) + 20
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)), c.w1: w1,
			c.w2: listed(12, div(0.5), ladderListed(c.less2...))}
	})
	rv := c.revaluer(t)
	added, tried, err := rv.Widen(context.Background(), c.wait)
	want := []string{c.w1Label + ": 1 listing, 1 added", c.w2Label + ": not sent: rate limit, 30 s"}
	if err != nil || added != 1 || !slices.Equal(tried, want) {
		t.Fatalf("first Widen: added %d, tried %q (want %q), %v", added, tried, want, err)
	}
	if !rv.CanWiden() {
		t.Error("CanWiden false: w2 is left and the bound is not used up")
	}
	c.advance(31 * time.Second)
	added, tried, err = rv.Widen(context.Background(), c.wait)
	if err != nil || added != 12 || !slices.Equal(tried, []string{c.w2Label + ": 12 listings, 12 added"}) {
		t.Errorf("second Widen: added %d, tried %q, %v", added, tried, err)
	}
	if w := c.widened(); !slices.Equal(w, []string{c.w1, c.w2}) {
		t.Errorf("sent %q, want w1 then w2", w)
	}
}

// CanWiden is true only when Widen would send a search now (the advisor's "Looking at more
// listings…" line).
func TestRevaluerCanWiden(t *testing.T) {
	// Thin with a search left: true; after Widen, not thin: false.
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	rv := c.revaluer(t)
	sent := c.ls.api.count("search")
	if !rv.CanWiden() || c.ls.api.count("search") != sent {
		t.Error("thin with a search left: CanWiden false (or it sent something)")
	}
	rv.Widen(context.Background(), nil)
	if rv.CanWiden() {
		t.Error("not thin after Widen: CanWiden true")
	}

	// The whole ladder climbed by the check: false.
	c = newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(1, div(2), ladderListed(c.all...)), c.w1: listed(1, div(1), ladderListed(c.less1...)),
			c.w2: listed(1, div(1), ladderListed(c.less2...))}
	})
	if rv := c.revaluer(t); rv.CanWiden() {
		t.Error("every search sent: CanWiden true")
	}

	// Not thin: false.
	c = newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.exact: join(listed(8, div(6), ladderListed(c.all...)), listed(8, div(2), ladderListed(c.less1...)))}
	})
	if rv := c.revaluer(t); rv.CanWiden() {
		t.Error("not thin: CanWiden true")
	}

	// The bound used up (near and w1 sent by Widen, still thin, w2 left):
	// false.
	c = newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		exact := listed(4, div(5), ladderListed(c.all...))
		exact.restrict = 5
		return map[string]searchAnswer{c.exact: exact, c.near: listed(3, div(4), ladderListed(c.all...)),
			c.w1: listed(2, div(2), ladderListed(c.less1...)), c.w2: listed(2, div(1), ladderListed(c.less2...))}
	})
	rv = c.revaluer(t)
	if !rv.CanWiden() {
		t.Error("before Widen: CanWiden false")
	}
	if _, tried, _ := rv.Widen(context.Background(), c.wait); len(tried) != MaxWidenSearches || rv.CanWiden() {
		t.Errorf("after Widen used the bound (%q): CanWiden true", tried)
	}
	if added, tried, err := rv.Widen(context.Background(), c.wait); added != 0 || tried != nil || err != nil {
		t.Errorf("Widen after the bound: %d, %q, %v", added, tried, err)
	}

	// No V0 (the pool gives the item no estimate): false, and Widen does
	// nothing.
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	res := handRes(t, rareHelmet())
	res.Item, res.Mine = keyedMine(), mineSummaryWith(keyedMine(), keyedMatcher, nil)
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	if rv.r.plan == nil || rv.r.plan.Ladder == nil {
		t.Fatal("the keyed helmet has no ladder: no test")
	}
	if rv.CanWiden() {
		t.Error("no V0: CanWiden true")
	}
	if added, tried, err := rv.Widen(context.Background(), nil); added != 0 || tried != nil || err != nil || api.count("search") != 0 {
		t.Errorf("no V0: Widen %d, %q, %v; %d searches", added, tried, err, api.count("search"))
	}
}

// A search Widen wanted but did not send is listed with its reason, nil error: the advice budget
// spent; out of time (the wait would run into the context's deadline; the context already
// ended).
func TestRevaluerWidenNotSentReasons(t *testing.T) {
	c := newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	rv := c.revaluer(t)
	for i := range MaxAdviceSearches { // five other searches: the helmet without one of its five lines
		name, _, _ := strings.Cut(widenNames[i], ":")
		if _, err := rv.Search(context.Background(), withoutLine(c.item, name), nil); err != nil {
			t.Fatalf("search %d: %v", i, err)
		}
	}
	sent := len(c.widened())
	added, tried, err := rv.Widen(context.Background(), nil)
	if added != 0 || err != nil || !slices.Equal(tried, []string{c.w1Label + ": not sent: search budget spent"}) || len(c.widened()) != sent {
		t.Errorf("budget spent: %d, %q, %v; %d sent", added, tried, err, len(c.widened())-sent)
	}
	if rv.CanWiden() {
		t.Error("budget spent: CanWiden true")
	}

	// A 6 s wait with 7 s left (2 s margin).
	c = newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		exact := listed(4, div(5), ladderListed(c.all...))
		exact.restrict = 6
		return map[string]searchAnswer{c.exact: exact, c.near: listed(9, div(4), ladderListed(c.all...))}
	})
	rv = c.revaluer(t)
	ctx, cancel := context.WithDeadline(context.Background(), c.ls.clock.Now().Add(7*time.Second))
	defer cancel()
	added, tried, err = rv.Widen(ctx, c.wait)
	if added != 0 || err != nil || !slices.Equal(tried, []string{c.nearLabel + ": not sent: out of time"}) || len(c.widened()) != 0 {
		t.Errorf("deadline: %d, %q, %v; sent %q", added, tried, err, c.widened())
	}

	// The context already ended.
	c = newWidenCase(t, func(c *widenCase) map[string]searchAnswer {
		return map[string]searchAnswer{c.near: listed(10, div(6), ladderListed(c.all...)),
			c.w1: listed(12, div(1), ladderListed(c.less1...))}
	})
	rv = c.revaluer(t)
	done, stop := context.WithCancel(context.Background())
	stop()
	added, tried, err = rv.Widen(done, nil)
	if added != 0 || err != nil || !slices.Equal(tried, []string{c.w1Label + ": not sent: out of time"}) || len(c.widened()) != 0 {
		t.Errorf("cancelled: %d, %q, %v; sent %q", added, tried, err, c.widened())
	}
}
