package price

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

// keyedMatcher is helmetMatcher with the projectile key mod and the lines the
// Revaluer tests add.
var keyedMatcher = func() fakeMatcher {
	m := fakeMatcher{
		"+1 to Level of all Projectile Skills": {ID: "explicit.stat_1202301673", Category: "explicit", Value: 1},
		"+50 to Evasion Rating":                {ID: "explicit.stat_2144192055", Category: "explicit", Value: 50},
		"Adds 3 to 9 Physical Damage":          {ID: "explicit.stat_1940865751", Category: "explicit", Value: 6},
		"15% increased Light Radius":           {ID: "explicit.stat_1263695895", Category: "explicit", Value: 15},
		"+80 to maximum Life":                  {ID: "explicit.stat_3299347043", Category: "explicit", Value: 80},
		"+30% to Cold Resistance":              {ID: "explicit.stat_4220027924", Category: "explicit", Value: 30},
	}
	for k, v := range helmetMatcher {
		m[k] = v
	}
	for v := 40; v < 70; v++ {
		m[fmt.Sprintf("+%d%% to Fire Resistance", v)] = stats.Match{ID: "explicit.stat_3372524247", Category: "explicit", Value: float64(v)}
	}
	return m
}()

// likeMine is a listed item with keyedMine's rolls (rarity, fire
// resistance, the projectile key).
func likeMine() map[string]any {
	return map[string]any{"name": "N", "baseType": "Archon Crown", "rarity": "Rare", "ilvl": 80, "explicitMods": []any{
		map[string]any{"description": "19% increased Rarity of Items found", "domain": "explicit", "hash": "stat.explicit.stat_3917489142"},
		map[string]any{"description": "+35% to Fire Resistance", "domain": "explicit", "hash": "stat.explicit.stat_3372524247"},
		map[string]any{"description": "+1 to Level of all Projectile Skills", "domain": "explicit", "hash": "stat.explicit.stat_1202301673"},
	}}
}

// revalueRun prices keyedMine through the fake API from n listings like it
// (ids id00, id01, …; 1, 2, … divine) on a fake clock.
func revalueRun(t *testing.T, n int) (*fakeAPI, Deps, *Result, *fakeClock) {
	t.Helper()
	api := newFakeAPI(t)
	for i := range n {
		api.prices = append(api.prices, div(float64(i+1)))
		api.items = append(api.items, likeMine())
	}
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	clock := newFakeClock()
	deps.Clock = clock
	res := Run(context.Background(), keyedMine(), opts(), deps, nil)
	if !slices.ContainsFunc(res.Compared, inPool) {
		t.Fatalf("no comparable listing: %+v", res.Compared)
	}
	return api, deps, res, clock
}

// withFire is item with its fire resistance line at v.
func withFire(item *parser.Item, v int) *parser.Item {
	c := *item
	c.Mods = slices.Clone(item.Mods)
	for i := range c.Mods {
		if c.Mods[i].Text == "+35% to Fire Resistance" {
			c.Mods[i].Text, c.Mods[i].Values = fmt.Sprintf("+%d%% to Fire Resistance", v), []float64{float64(v)}
		}
	}
	return &c
}

// handRes is a result for item priced from one listing like it at 1 divine.
func handRes(t *testing.T, item *parser.Item) *Result {
	t.Helper()
	mine := mineSummaryWith(item, keyedMatcher, nil)
	theirs := mineSummaryWith(item, keyedMatcher, nil)
	c := compareIn(item.Class, mine, theirs)
	return &Result{Item: item, League: testLeague, Mine: mine,
		Compared: []Listing{{ID: "a", Amount: 1, Currency: "divine", Divine: 1, Status: ListingUsed, Item: theirs, Cmp: &c}}}
}

// Craft spec revision 5: the checked item itself is V0 exactly — the
// check's pool estimate on the pool compared with it — its range V0, its
// confidence the check's at most medium, its support and listings the
// check's.
func TestRevaluerValueOfCheckedItem(t *testing.T) {
	_, deps, res, clock := revalueRun(t, 5)
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	v := rv.Value(res.Item)
	e := estimatePoolWith(slices.Clone(res.Compared), res.Item.Class, clock.Now(), defaultParams())
	if e.Value <= 0 || math.Abs(v.Divine-e.Value) > 1e-9 || v.Low != v.Divine || v.High != v.Divine || e.Confidence != ConfidenceMedium ||
		v.Confidence != e.Confidence || v.Support != e.Support || v.Listings != e.Used || v.Unpriced != "" {
		t.Errorf("value %+v, pool %+v", v, e)
	}
	if _, _, _, _, v0 := rv.Model(); v0 != v.Divine {
		t.Errorf("model V0 %v, value %v", v0, v.Divine)
	}
}

func TestRevaluerValueOfHypothetical(t *testing.T) {
	_, deps, res, _ := revalueRun(t, 5)
	type state struct {
		cmp  *Comparison
		sets bool
	}
	before := []state{}
	for _, l := range res.Compared {
		before = append(before, state{l.Cmp, l.Sets})
	}
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	hyp := *res.Item
	hyp.Mods = slices.DeleteFunc(slices.Clone(res.Item.Mods), func(m parser.Mod) bool { return m.Text == "+1 to Level of all Projectile Skills" })
	with, without := rv.Value(res.Item), rv.Value(&hyp)
	if without.Unpriced != "" || without.Divine <= 0 || without.Divine >= with.Divine {
		t.Errorf("without the key %+v, with %+v", without, with)
	}
	if again := rv.Value(&hyp); again != without {
		t.Errorf("again %+v", again)
	}
	for i, l := range res.Compared {
		if l.Cmp != before[i].cmp || l.Sets != before[i].sets {
			t.Errorf("listing %d changed", i)
		}
	}
}

func TestRevaluerUnpriced(t *testing.T) {
	ctx := context.Background()
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	add := func(item *parser.Item, text string) *parser.Item {
		c := *item
		c.Mods = append(slices.Clone(item.Mods), parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: text, Header: 9})
		return &c
	}
	body := &parser.Item{Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Vile Robe", ItemLevel: 80,
		Properties: map[string]float64{"Evasion Rating": 500},
		Mods:       []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance", Header: 1}}}
	bow := &parser.Item{Advanced: true, Class: "Bows", Rarity: parser.RarityRare, BaseType: "Gemini Bow", ItemLevel: 80,
		Properties: map[string]float64{"Physical Damage": 50, "Attacks per Second": 1.2},
		Mods:       []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance", Header: 1}}}
	// Armour 100 with +500 to Armour; physical damage 5 with 30 to 40 added.
	badBody := &parser.Item{Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Vile Robe", ItemLevel: 80,
		Properties: map[string]float64{"Armour": 100},
		Mods: []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "+500 to Armour", Values: []float64{500}, Header: 1},
			{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance", Values: []float64{35}, Header: 2}}}
	badBow := &parser.Item{Advanced: true, Class: "Bows", Rarity: parser.RarityRare, BaseType: "Gemini Bow", ItemLevel: 80,
		Properties: map[string]float64{"Physical Damage": 5, "Attacks per Second": 1.2},
		Mods: []parser.Mod{{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "Adds 30 to 40 Physical Damage", Values: []float64{30, 40}, Header: 1},
			{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 3, Text: "+35% to Fire Resistance", Values: []float64{35}, Header: 2}}}
	for _, c := range []struct {
		name string
		item *parser.Item
		hyp  func(*parser.Item) *parser.Item
		want string
	}{
		// A local line is valued through the recomputed properties, unless the lines do not
		// explain them.
		{"body: local evasion", body, func(it *parser.Item) *parser.Item { return add(it, "+50 to Evasion Rating") }, ""},
		{"bow: local damage", bow, func(it *parser.Item) *parser.Item { return add(it, "Adds 3 to 9 Physical Damage") }, ""},
		{"body: Armour the lines cannot explain", badBody, func(it *parser.Item) *parser.Item { return add(it, "+50 to Evasion Rating") }, UnpricedDefences},
		{"bow: physical the lines cannot explain", badBow, func(it *parser.Item) *parser.Item { return add(it, "Adds 3 to 9 Physical Damage") }, UnpricedDPS},
		{"bow: a line without a stat", bow, func(it *parser.Item) *parser.Item { return add(it, "Something new in 1.0") }, UnpricedNoStat},
		{"body: the line removed has no stat", add(body, "Something new in 1.0"), func(it *parser.Item) *parser.Item { return body }, UnpricedNoStat},
		{"body: the checked item", body, func(it *parser.Item) *parser.Item { return it }, ""},
		{"bow: life added", bow, func(it *parser.Item) *parser.Item { return add(it, "+80 to maximum Life") }, ""},
	} {
		rv, err := NewRevaluer(ctx, handRes(t, c.item), opts(), deps)
		if err != nil {
			t.Fatal(err)
		}
		v := rv.Value(c.hyp(c.item))
		if v.Unpriced != c.want || (c.want != "" && (v.Divine != 0 || v.Confidence != ConfidenceNone)) || (c.want == "" && v.Divine <= 0) {
			t.Errorf("%s: %+v, want unpriced %q", c.name, v, c.want)
		}
	}
	if UnpricedDPS != "dps" || UnpricedDefences != "defences" || UnpricedNoStat != "no stat" {
		t.Error("unpriced reasons")
	}
}

func TestRevaluerSearch(t *testing.T) {
	ctx := context.Background()
	api, deps, res, _ := revalueRun(t, 2)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	v0 := rv.Value(res.Item)
	api.mu.Lock()
	api.prices = []trade.Price{div(1), div(2), div(3), div(4)} // id00, id01 known; id02, id03 new
	api.items = []map[string]any{likeMine(), likeMine(), likeMine(), likeMine()}
	api.mu.Unlock()
	searches := api.count("search")
	waits := 0
	wait := func(time.Duration) { waits++ }
	added, err := rv.Search(ctx, withFire(res.Item, 40), wait)
	if err != nil || added != 2 || api.count("search") != searches+1 {
		t.Fatalf("search: added %d, %v, searches %d", added, err, api.count("search")-searches)
	}
	// The pool has the two new listings (n); V0 and what it rests on stay the check's.
	if _, n, _, _, _ := rv.Model(); n != 4 {
		t.Errorf("after the search: n %d, want 4", n)
	}
	if v := rv.Value(res.Item); v != v0 {
		t.Errorf("after the search: %+v, before %+v", v, v0)
	}
	// The same hypothetical again: from the result cache, nothing added, no
	// request, no budget spent.
	if added, err := rv.Search(ctx, withFire(res.Item, 40), wait); err != nil || added != 0 || api.count("search") != searches+1 {
		t.Errorf("again: added %d, %v", added, err)
	}
	for _, v := range []int{45, 50, 55, 60} {
		if _, err := rv.Search(ctx, withFire(res.Item, v), wait); err != nil {
			t.Fatalf("fire %d: %v", v, err)
		}
	}
	if api.count("search") != searches+5 {
		t.Fatalf("%d searches", api.count("search")-searches)
	}
	if _, err := rv.Search(ctx, withFire(res.Item, 65), wait); !errors.Is(err, ErrAdviceBudget) || api.count("search") != searches+5 {
		t.Errorf("6th: %v, %d searches", err, api.count("search")-searches)
	}
	if waits != 0 || MaxAdviceSearches != 5 {
		t.Errorf("waits %d", waits)
	}
}

func TestRevaluerSearchWaits(t *testing.T) {
	ctx := context.Background()
	restrict := func(deps Deps, clock *fakeClock, d time.Duration) {
		l := trade.NewLimiter(deps.CacheDir, clock)
		tk, err := l.Acquire(ctx, trade.PolicySearch)
		if err != nil {
			t.Fatal(err)
		}
		l.Observe(tk, http.Header{
			"X-Rate-Limit-Policy": {"trade-search-request-limit"}, "X-Rate-Limit-Rules": {"Ip"},
			"X-Rate-Limit-Ip": {"100:10:60"}, "X-Rate-Limit-Ip-State": {fmt.Sprintf("1:10:%d", int(d.Seconds()))},
		}, http.StatusOK)
	}
	api, deps, res, clock := revalueRun(t, 3)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	restrict(deps, clock, 4*time.Second)
	var waited []time.Duration
	searches := api.count("search")
	if _, err := rv.Search(ctx, withFire(res.Item, 40), func(d time.Duration) { waited = append(waited, d) }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(waited, []time.Duration{4 * time.Second}) || api.count("search") != searches+1 {
		t.Errorf("waited %v, searches %d", waited, api.count("search")-searches)
	}

	restrict(deps, clock, 11*time.Second)
	waited = nil
	var rl *trade.RateLimitError
	if _, err := rv.Search(ctx, withFire(res.Item, 45), func(d time.Duration) { waited = append(waited, d) }); !errors.As(err, &rl) ||
		len(waited) != 0 || api.count("search") != searches+1 {
		t.Errorf("11 s: %v, waited %v, searches %d", err, waited, api.count("search")-searches)
	}
}

func TestRevaluerReplaceable(t *testing.T) {
	item := keyedMine()
	item.Mods = append(item.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 2, Text: "15% increased Light Radius"})
	for i := range item.Mods {
		item.Mods[i].Header = i + 1
	}
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	rv, err := NewRevaluer(context.Background(), handRes(t, item), opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	// 1 rarity (1 unit), 2 local armour, 3 fire resistance (0.7, feeds the
	// resistance total), 4 the key, 5 trash: only the trash.
	if got := rv.Replaceable(item); !slices.Equal(got, []int{5}) {
		t.Errorf("replaceable %v, want [5]", got)
	}
	if ReplaceableUnits != 0.2 {
		t.Errorf("ReplaceableUnits %v", ReplaceableUnits)
	}
	// A tier-8 fire resistance adds 0.15 units, but beside a cold resistance
	// it feeds the resistance total the near search filters on: not
	// replaceable.
	low := withFire(item, 40)
	for i := range low.Mods {
		if low.Mods[i].Text == "+40% to Fire Resistance" {
			low.Mods[i].Tier = 8
		}
	}
	low.Mods = append(low.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 2, Text: "+30% to Cold Resistance", Header: 6})
	plan := trade.BuildQueryWith(low, keyedMatcher, fakeLookup{}, nil)
	if !feedsPseudo(pseudoFilters(plan), "+40% to Fire Resistance", true) {
		t.Fatalf("the near search does not filter the resistance total: %+v", plan.Ladder)
	}
	if got := rv.Replaceable(low); !slices.Equal(got, []int{5}) {
		t.Errorf("tier-8 fire resistance: replaceable %v, want [5]", got)
	}
}

func TestCurrencyCostMatchesCheckedUnits(t *testing.T) {
	api, deps, res, _ := revalueRun(t, 5)
	res.Rates = Rates{ExaltedPerDivine: 119.6, ChaosPerDivine: 13.9}
	v, err := NewRevaluer(t.Context(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	hits := api.count("ninja")
	for name, unit := range map[string]Unit{"Exalted Orb": UnitExalted, "Chaos Orb": UnitChaos, "Divine Orb": UnitDivine} {
		d, ok := CheckedCost(t.Context(), deps, opts(), res, name)
		other, known := v.Cost(t.Context(), name)
		amount, valid := res.Rates.FromDivine(d, unit)
		if !ok || !known || !valid || math.Abs(amount.Value-1) > 1e-10 || d != other {
			t.Fatal(name, d, other, amount)
		}
	}
	if api.count("ninja") != hits {
		t.Fatal("refetched a known rate")
	}
	if _, ok := res.Rates.orbCost("Greater Exalted Orb"); ok {
		t.Fatal("higher grade received basic rate")
	}
}

func TestCurrencyCost(t *testing.T) {
	ctx := context.Background()
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	if v, ok := CurrencyCost(ctx, deps, opts(), "Divine Orb"); v != 1 || !ok || api.count("ninja") != 0 {
		t.Errorf("divine: %v %v, %d requests", v, ok, api.count("ninja"))
	}
	// The exalted orb's quote from the fake's poe.ninja currency overview:
	// the same number the check's rates give (1 / exalted per divine).
	res := Run(ctx, currency("Exalted Orb"), opts(), api.deps(t, t.TempDir()), nil)
	v, ok := CurrencyCost(ctx, deps, opts(), "Exalted Orb")
	if !ok || res.Rates.ExaltedPerDivine <= 0 || math.Abs(v-1/res.Rates.ExaltedPerDivine) > 1e-3*v {
		t.Errorf("exalted: %v %v, rates %+v", v, ok, res.Rates)
	}
	if v, ok := CurrencyCost(ctx, deps, opts(), "Mirror of Nothing"); v != 0 || ok {
		t.Errorf("unknown: %v %v", v, ok)
	}
}

func TestCurrencyCostOffline(t *testing.T) {
	ctx := context.Background()
	api := newFakeAPI(t)
	api.ninjaDown = true
	if v, ok := CurrencyCost(ctx, api.deps(t, t.TempDir()), opts(), "Exalted Orb"); v != 0 || ok {
		t.Errorf("poe.ninja down: %v %v", v, ok)
	}
	api = newFakeAPI(t)
	o := opts()
	o.DisableNinja = true
	if v, ok := CurrencyCost(ctx, api.deps(t, t.TempDir()), o, "Exalted Orb"); v != 0 || ok || api.count("ninja") != 0 {
		t.Errorf("poe.ninja disabled: %v %v, %d requests", v, ok, api.count("ninja"))
	}
}

func TestNewRevaluerNeedsListings(t *testing.T) {
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	res := handRes(t, keyedMine())
	res.Compared[0].Cmp = nil // not compared
	if rv, err := NewRevaluer(context.Background(), res, opts(), deps); err == nil || rv != nil {
		t.Errorf("no comparable listing: %v, %v", rv, err)
	}
	if rv, err := NewRevaluer(context.Background(), nil, opts(), deps); err == nil || rv != nil {
		t.Errorf("no result: %v, %v", rv, err)
	}
}

// Spec 4.1 of the craft advisor: Value on 200 listings within 2 ms.
func BenchmarkRevaluerValue(b *testing.B) {
	item := keyedMine()
	mine := mineSummaryWith(item, keyedMatcher, nil)
	res := &Result{Item: item, League: testLeague, Mine: mine}
	for i := range 200 {
		theirs := mineSummaryWith(withFire(item, 40+i%30), keyedMatcher, nil)
		c := compareIn(item.Class, mine, theirs)
		res.Compared = append(res.Compared, Listing{ID: fmt.Sprintf("l%03d", i), Amount: float64(1 + i%7), Currency: "divine",
			Divine: float64(1 + i%7), Status: ListingUsed, Item: theirs, Cmp: &c})
	}
	rv, err := NewRevaluer(context.Background(), res, opts(), Deps{Stats: keyedMatcher, GameLookup: fakeLookup{}, CacheDir: b.TempDir()})
	if err != nil {
		b.Fatal(err)
	}
	hyp := withFire(item, 45)
	b.ResetTimer()
	for range b.N {
		rv.value(hyp) // not memoised
	}
}

// restrictPolicy restricts policy for d in deps' shared limiter state (as
// another process's answer would).
func restrictPolicy(t *testing.T, deps Deps, clock *fakeClock, policy string, d time.Duration) {
	t.Helper()
	l := trade.NewLimiter(deps.CacheDir, clock)
	tk, err := l.Acquire(context.Background(), policy)
	if err != nil {
		t.Fatal(err)
	}
	l.Observe(tk, http.Header{
		"X-Rate-Limit-Policy": {policy}, "X-Rate-Limit-Rules": {"Ip"},
		"X-Rate-Limit-Ip": {"100:4:60"}, "X-Rate-Limit-Ip-State": {fmt.Sprintf("1:4:%d", int(d.Seconds()))},
	}, http.StatusOK)
}

// B3-M1: each search goes out and its fetch is held back by the fetch limiter; a search that
// went out is never given back, so one Revaluer sends at most MaxAdviceSearches.
func TestRevaluerFetchLimitedSearchesCount(t *testing.T) {
	ctx := context.Background()
	api, deps, res, clock := revalueRun(t, 3)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	restrictPolicy(t, deps, clock, trade.PolicyFetch, 30*time.Second)
	searches := api.count("search")
	var last error
	for i := range 8 {
		if _, last = rv.Search(ctx, withFire(res.Item, 40+i), nil); errors.Is(last, ErrAdviceBudget) {
			break
		}
	}
	if n := api.count("search") - searches; n != MaxAdviceSearches || !errors.Is(last, ErrAdviceBudget) {
		t.Errorf("%d searches sent, last error %v; want %d, then ErrAdviceBudget", n, last, MaxAdviceSearches)
	}
}

// B3-M1: a search that never went out keeps its budget: a refused wait, a
// context cancelled before sending.
func TestRevaluerUnsentSearchKeepsBudget(t *testing.T) {
	ctx := context.Background()
	api, deps, res, clock := revalueRun(t, 3)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	searches := api.count("search")
	restrictPolicy(t, deps, clock, trade.PolicySearch, 11*time.Second)
	var rl *trade.RateLimitError
	if _, err := rv.Search(ctx, withFire(res.Item, 40), nil); !errors.As(err, &rl) {
		t.Fatalf("refused wait: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	clock.Sleep(ctx, 12*time.Second) // the search restriction is over
	if _, err := rv.Search(cancelled, withFire(res.Item, 41), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if api.count("search") != searches {
		t.Fatalf("%d searches sent", api.count("search")-searches)
	}
	for i := range MaxAdviceSearches {
		if _, err := rv.Search(ctx, withFire(res.Item, 50+i), nil); err != nil {
			t.Fatalf("search %d after two unsent ones: %v", i+1, err)
		}
	}
	if _, err := rv.Search(ctx, withFire(res.Item, 60), nil); !errors.Is(err, ErrAdviceBudget) || api.count("search") != searches+MaxAdviceSearches {
		t.Errorf("then: %v, %d sent", err, api.count("search")-searches)
	}
}

// B3-M3: a Search that adds listings while Value is computing (after it took its snapshot of the
// pool) must not leave that Value's result in the memo. The interleaving is forced through the
// afterSnapshot hook. V0 is pinned and the check's pool's model is made with the Revaluer, so
// the stale value is one of a changed item, made on the pool after a first Search (6 listings,
// too few to fit: b is SlopeThin) while a second adds three listings with more lines that make
// the pool fit one.
func TestRevaluerMemoAfterConcurrentSearch(t *testing.T) {
	ctx := context.Background()
	api, deps, res, _ := revalueRun(t, 2)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	api.prices = []trade.Price{div(1), div(2), div(3), div(4), div(3), div(2)} // id02–id05 new
	api.items = []map[string]any{likeMine(), likeMine(), likeMine(), likeMine(), likeMine(), likeMine()}
	api.mu.Unlock()
	if added, err := rv.Search(ctx, withFire(res.Item, 40), nil); added != 4 || err != nil {
		t.Fatalf("first search: added %d, %v", added, err)
	}
	api.mu.Lock() // id06–id08 new, with more lines
	api.prices = append(api.prices, div(6), div(9), div(12))
	api.items = append(api.items, likeMineWith("+80 to maximum Life"), likeMineWith("+80 to maximum Life"),
		likeMineWith("+80 to maximum Life", "+30% to Cold Resistance"))
	api.mu.Unlock()
	searched := false
	rv.afterSnapshot = func() {
		if !searched {
			searched = true
			if added, err := rv.Search(ctx, withFire(res.Item, 50), nil); added != 3 || err != nil {
				t.Errorf("second search: added %d, %v", added, err)
			}
		}
	}
	h := withFire(res.Item, 45)
	stale := rv.Value(h) // computed on the 6 listings of its snapshot
	fresh := rv.Value(h)
	b, n, _, fit, _ := rv.Model()
	if !searched || n != 9 || !fit || b == SlopeThin || fresh == stale || fresh != rv.value(h) {
		t.Errorf("after the search (n %d, b %v, fitted %v): %+v, before %+v (the stale value stayed in the memo)", n, b, fit, fresh, stale)
	}
}

// Craft spec revision 5: "no support" is a pool that gives the checked item
// no estimate. Here the check's one listing lacks the item's key (the
// check's comparison said otherwise): compared with the item it is
// incomparable, so the pool has no V0 and nothing is valued, the item
// itself included.
func TestRevaluerNoSupport(t *testing.T) {
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	res := handRes(t, rareHelmet()) // its listing: the helmet without the key
	res.Item, res.Mine = keyedMine(), mineSummaryWith(keyedMine(), keyedMatcher, nil)
	rv, err := NewRevaluer(context.Background(), res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range []*parser.Item{keyedMine(), withFire(keyedMine(), 45)} {
		if v := rv.Value(it); v != (Valuation{Unpriced: UnpricedNoSupport}) || UnpricedNoSupport != "no support" {
			t.Errorf("%+v", v)
		}
	}
	if b, n, fitted, hasFit, v0 := rv.Model(); v0 != 0 || n != 0 || hasFit || fitted != 0 || b != SlopeThin {
		t.Errorf("model: b %v, n %d, fitted %v %v, V0 %v", b, n, fitted, hasFit, v0)
	}
}

// The memo tells apart lines that differ only in their tier (another tier has other value
// units): the helmet with life added at tier 1 is worth more than with it at tier 8, memoised or
// not.
func TestRevaluerMemoByTier(t *testing.T) {
	api := newFakeAPI(t)
	deps := api.deps(t, t.TempDir())
	deps.Stats = keyedMatcher
	rv, err := NewRevaluer(context.Background(), handRes(t, rareHelmet()), opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	life := func(tier int) *parser.Item { // the helmet with +80 life at tier n
		it := rareHelmet()
		it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: tier, Text: "+80 to maximum Life",
			Values: []float64{80}, Header: 9})
		return it
	}
	t1, t8 := rv.Value(life(1)), rv.Value(life(8))
	if t1.Divine <= t8.Divine || t8 != rv.value(life(8)) || t1 != rv.value(life(1)) {
		t.Errorf("tier 1 %+v, tier 8 %+v (unmemoised %+v)", t1, t8, rv.value(life(8)))
	}
}

// Concurrent goroutines valuing, one searching, one reading the check's listings deeply as the
// overlay does. Under -race it finds any write to what the Result shares; without, it checks
// that the Result reads the same afterwards.
func TestRevaluerRace(t *testing.T) {
	ctx := context.Background()
	api, deps, res, _ := revalueRun(t, 8)
	before, err := json.Marshal(res.Compared)
	if err != nil {
		t.Fatal(err)
	}
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	api.prices = []trade.Price{div(1), div(2), div(3), div(4)}
	api.items = []map[string]any{likeMine(), likeMine(), likeMine(), likeMine()}
	api.mu.Unlock()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	sum := 0.0
	wg.Add(1)
	go func() { // the overlay
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			for _, l := range res.Compared {
				sum += l.Divine
				_, _, _ = l.Status, l.Sets, l.Stuck
				if l.Cmp != nil {
					sum += l.Cmp.Units + l.Cmp.Deficit + l.Cmp.Match
					for _, d := range l.Cmp.Mods {
						if d.Theirs != nil {
							sum += d.Theirs.Value
							_ = d.Theirs.Text
						}
						if d.Mine != nil {
							sum += d.Mine.Value
						}
					}
				}
				if l.Item != nil {
					for _, m := range l.Item.Mods {
						sum += m.Value
						_, _ = m.Text, m.Role
					}
				}
			}
			for _, m := range res.Mine.Mods {
				sum += m.Value
			}
			_ = res.Item.Mods
		}
	}()
	for g := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 30 {
				rv.Value(withFire(res.Item, 40+(g*7+i)%25))
				rv.Value(res.Item)
			}
		}()
	}
	for _, v := range []int{41, 42, 43} {
		if _, err := rv.Search(ctx, withFire(res.Item, v), nil); err != nil {
			t.Fatal(err)
		}
	}
	close(stop)
	wg.Wait()
	if after, _ := json.Marshal(res.Compared); !bytes.Equal(after, before) {
		t.Error("the Result's listings changed")
	}
}

// likeMineWith is likeMine with the extra explicit lines (keyedMatcher's).
func likeMineWith(extra ...string) map[string]any {
	it := likeMine()
	mods := it["explicitMods"].([]any)
	for _, text := range extra {
		mods = append(mods, map[string]any{"description": text, "domain": "explicit", "hash": "stat." + keyedMatcher[text].ID})
	}
	it["explicitMods"] = mods
	return it
}

// Craft spec revision 5: a pool of 5 listings cannot fit a slope (b is
// SlopeThin); once a search adds four listings with more lines, the model is
// recomputed on the 9: b = (n × fitted + 8 × SlopeThin) / (n + 8), fitted
// the slope the check's estimator fits on the pool compared with the item.
// V0 stays the check's.
func TestRevaluerModelAfterSearch(t *testing.T) {
	ctx := context.Background()
	api, deps, res, clock := revalueRun(t, 5)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	b, n, fitted, hasFit, v0 := rv.Model()
	if b != SlopeThin || n != 5 || hasFit || fitted != 0 || v0 <= 0 || v0 != rv.Value(res.Item).Divine {
		t.Errorf("5 listings: b %v, n %d, fitted %v %v, V0 %v", b, n, fitted, hasFit, v0)
	}
	api.mu.Lock() // id00–id04 known; id05–id08 new, with one or two more lines
	api.prices = []trade.Price{div(1), div(2), div(3), div(4), div(5), div(4), div(6), div(9), div(12)}
	api.items = []map[string]any{likeMine(), likeMine(), likeMine(), likeMine(), likeMine(),
		likeMineWith("+80 to maximum Life"), likeMineWith("+80 to maximum Life"),
		likeMineWith("+80 to maximum Life", "+30% to Cold Resistance"), likeMineWith("+80 to maximum Life", "+30% to Cold Resistance")}
	api.mu.Unlock()
	if added, err := rv.Search(ctx, withFire(res.Item, 40), nil); added != 4 || err != nil {
		t.Fatalf("search: added %d, %v", added, err)
	}
	first := v0
	b, n, fitted, hasFit, v0 = rv.Model()
	pool := slices.Clone(rv.pool)
	for i := range pool {
		c := compareIn(rv.class, rv.mine, pool[i].Item)
		pool[i].Cmp = &c
	}
	e := estimatePoolWith(pool, rv.class, clock.Now(), defaultParams())
	want := min(HypSlopeMax, max(HypSlopeMin, (9*e.Slope+SlopePriorWeight*SlopeThin)/(9+SlopePriorWeight)))
	// V0 stays the check's: only n and the slope come from the larger pool.
	if n != 9 || !hasFit || fitted != e.Slope || e.Slope == SlopeThin || math.Abs(b-want) > 1e-12 || v0 != first ||
		rv.Value(res.Item).Divine != first {
		t.Errorf("9 listings: b %v (want %v), n %d, fitted %v %v (pool %v), V0 %v (the check's %v)", b, want, n, fitted, hasFit, e.Slope, v0, first)
	}
}

// Craft spec revision 5: a valued item carries the check's confidence, at
// most medium (high → medium, medium → medium, low → low), and the check's
// support and listings.
func TestRevaluerConfidenceCapped(t *testing.T) {
	for _, c := range []struct {
		n           int
		check, want Confidence
	}{{16, ConfidenceHigh, ConfidenceMedium}, {8, ConfidenceMedium, ConfidenceMedium}, {3, ConfidenceMedium, ConfidenceMedium}, {1, ConfidenceLow, ConfidenceLow}} {
		_, deps, res, clock := revalueRun(t, c.n)
		e := estimatePoolWith(slices.Clone(res.Compared), res.Item.Class, clock.Now(), defaultParams())
		if e.Confidence != c.check {
			t.Fatalf("%d listings: the check is %s, want %s", c.n, e.Confidence, c.check)
		}
		rv, err := NewRevaluer(context.Background(), res, opts(), deps)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range []*parser.Item{res.Item, withFire(res.Item, 40), withFire(res.Item, 60)} {
			if v := rv.Value(it); v.Confidence != c.want || v.Support != e.Support || v.Listings != e.Used || v.Unpriced != "" {
				t.Errorf("%d listings (%s): %+v, want %s, support %v, %d listings", c.n, c.check, v, c.want, e.Support, e.Used)
			}
		}
	}
}
