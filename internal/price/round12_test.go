package price

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// parsePath parses the item text at path (relative to this package).
func parsePath(t *testing.T, path string) *parser.Item {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(b))
	if err != nil || it == nil {
		t.Fatalf("%s: %v", path, err)
	}
	return it
}

// A6: a local "#% increased Critical Hit Chance" on a weapon whose Critical
// Hit Chance is 0 is trash on the user's item and on a listing (0 units);
// on a weapon that can crit, and a flat crit line, nothing changes.
func TestDeadLocalCritTrash(t *testing.T) {
	const crit = "28% increased Critical Hit Chance"
	mine := mineSummaryWith(parsePath(t, filepath.Join("testdata", "reprop", "items1_warstaff_dps__01_Rapture_Roar.txt")), snapshotStats(t), modvalue.Default())
	roleOf := func(s *ItemSummary, text string) modvalue.Role {
		for _, m := range s.Mods {
			if m.Text == text {
				return m.Role
			}
		}
		t.Fatalf("no line %q", text)
		return modvalue.Normal
	}
	if r := roleOf(mine, crit); r != modvalue.Trash {
		t.Errorf("Rapture Roar's crit line: role %q, want trash", r)
	}
	if _, ok := profileOf(mine, "Quarterstaves")["stat_2375316951"]; ok {
		t.Error("the dead crit line has value units in the profile")
	}
	listed := func(critProp string, lines ...string) *ItemSummary {
		var mods []trade.ItemMod
		for _, l := range lines {
			mods = append(mods, trade.ItemMod{Description: l, Domain: "explicit"})
		}
		d := trade.ItemDetails{BaseType: "Sinister Quarterstaff", Rarity: "Rare", Properties: []trade.ItemProperty{
			{Name: "[Physical] Damage", Values: []trade.PropertyValue{{Text: "100-200"}}},
			{Name: "[Critical|Critical Hit] Chance", Values: []trade.PropertyValue{{Text: critProp}}},
			{Name: "Attacks per Second", Values: []trade.PropertyValue{{Text: "1.40"}}},
		}, Mods: map[string][]trade.ItemMod{"explicitMods": mods}}
		return listedItemSummaryWith(d, snapshotStats(t), modvalue.Default(), "Quarterstaves")
	}
	if r := roleOf(listed("0.00%", "37% increased Critical Hit Chance"), "37% increased Critical Hit Chance"); r != modvalue.Trash {
		t.Errorf("a listing's dead crit line: role %q, want trash", r)
	}
	if r := roleOf(listed("10.00%", "37% increased Critical Hit Chance"), "37% increased Critical Hit Chance"); r == modvalue.Trash {
		t.Error("a crit line on a weapon with 10 % crit is trash")
	}
	if r := roleOf(listed("0.00%", "+1.5% to Critical Hit Chance"), "+1.5% to Critical Hit Chance"); r == modvalue.Trash {
		t.Error("a flat crit line is trash")
	}
}

// A1: a search that finds enough listings no longer ends the climb while
// the pool of every listing found so far has a support below
// MinPricedSupport: near finds 6 listings far better than the user's item
// (support about 0), so the core runs, and its close listings price the
// item.
func TestRunClimbsOnSupport(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	far := ladderListed("dmg", "spell", "fire", "rar", "crit", "attack", "cast", "cold", "spirit")
	close := ladderListed("dmg", "spell", "fire")
	ls := newLadderSetup(t, map[string]searchAnswer{nearKey: listed(6, div(50), far), "dmg:90 spell:27": listed(4, div(2), close)})
	res, s, _ := ls.run(t, context.Background(), item, m)
	q := ls.queries()
	if len(q) < 3 || q[0] != exactKey || q[1] != nearKey || q[2] != "dmg:90 spell:27" {
		t.Fatalf("searches = %q, want exact, near, the core first", q)
	}
	if res.Headline.Value > 3 {
		t.Errorf("headline %v, want about 2 divine (the close listings), tried %q", res.Headline, s.Tried)
	}
	// With close listings in the near search it ends there as before.
	ls = newLadderSetup(t, map[string]searchAnswer{nearKey: listed(6, div(2), close)})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); len(q) != 2 || q[1] != nearKey {
		t.Errorf("close near listings: searches = %q, want exact and near only", q)
	}
}

// rulesOff is the estimator without the optional rules: A2, A3 and A4 off, and the
// single-listing quantile.
func rulesOff() estParams {
	p := defaultParams()
	p.BetterMargin, p.StuckCapFactor, p.AdaptiveBandwidth = 0, 0, false
	p.InterpolatedQuantile = false
	return p
}

// A2: the cheapest listing that is not fresh, lacks at most CloseDeficit and
// is better by Surplus − Deficit ≥ BetterMargin bounds the estimate and
// High; when it binds it sets the price, the basis is "below", the
// confidence at most low.
func TestPoolBetterListingBounds(t *testing.T) {
	if BetterMargin != 1.5 || CloseDeficit != 1.25 {
		t.Fatalf("BetterMargin %v, CloseDeficit %v", BetterMargin, CloseDeficit)
	}
	close := func() []Listing {
		var ls []Listing
		for range 8 {
			ls = append(ls, cl(14, 0.1, 0.1, 3*time.Hour))
		}
		return ls
	}
	p := rulesOff()
	p.BetterMargin = BetterMargin
	ls := append(close(), cl(0.5, 0.5, 2.1, 5*time.Hour)) // better by 1.6
	e := estimatePoolWith(ls, "", poolNow, p)
	if e.Value != 0.5 || e.High != 0.5 || e.Sets != 8 || e.Better != 8 || e.Basis != BasisBelow || e.Confidence != ConfidenceLow {
		t.Errorf("bound: %+v", e)
	}
	if e0 := estimatePoolWith(append(close(), cl(0.5, 0.5, 2.1, 5*time.Hour)), "", poolNow, rulesOff()); e0.Value < 10 {
		t.Fatalf("without the rule: %v", e0.Value)
	}
	for _, c := range []struct {
		name string
		l    Listing
	}{
		{"fresh (30 min)", cl(0.5, 0.5, 2.1, 30*time.Minute)},
		{"lacks 1.3 units", cl(0.5, 1.3, 3, 5*time.Hour)},
		{"better by 1.4 only", cl(0.5, 0.5, 1.9, 5*time.Hour)},
		{"dearer than the estimate", cl(30, 0.5, 2.1, 5*time.Hour)},
	} {
		e := estimatePoolWith(append(close(), c.l), "", poolNow, p)
		if e.Better != -1 || e.Value < 10 || e.Basis == BasisBelow {
			t.Errorf("%s: %+v", c.name, e)
		}
	}
	// It bounds High even when it does not bind the estimate.
	ls = append(close(), cl(14.5, 0.5, 2.1, 5*time.Hour), cl(40, 0, 0.3, 3*time.Hour), cl(40, 0, 0.3, 3*time.Hour), cl(40, 0, 0.3, 3*time.Hour))
	if e := estimatePoolWith(ls, "", poolNow, p); e.High > 14.5 || e.Better != -1 {
		t.Errorf("High %v above the better listing's 14.5 (value %v)", e.High, e.Value)
	}
}

// A3: a close listing unsold for StuckAge bounds the estimate at
// stuckCapFactor × its adjusted ask; the basis is then "below", and the
// stuck rule (caution, confidence) is as before.
func TestPoolStuckListingBounds(t *testing.T) {
	if stuckCapFactor != 2 {
		t.Fatalf("stuckCapFactor %v", stuckCapFactor)
	}
	p := rulesOff()
	p.StuckCapFactor = stuckCapFactor
	ls := []Listing{cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour),
		cl(1, 0.5, 0, 20*time.Hour)}
	e0 := estimatePoolWith(slices.Clone(ls), "", poolNow, rulesOff())
	e := estimatePoolWith(ls, "", poolNow, p)
	// Its adjusted ask: 1 × 10^(SlopeThin × 0.5) (it lacks 0.5 units).
	want := 2 * math.Pow(10, SlopeThin*0.5)
	if e0.Value != 10 || math.Abs(e.Value-want) > 1e-9 || e.Sets != 4 || e.Basis != BasisBelow || e.Stuck != 4 {
		t.Errorf("bound: before %v; after %+v, want %.4f", e0.Value, e, want)
	}
	// 11 h, or lacking 1.3 units: no bound.
	for _, l := range []Listing{cl(1, 0.5, 0, 11*time.Hour), cl(1, 1.3, 0, 20*time.Hour)} {
		ls := []Listing{cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour), cl(10, 0.2, 0, 2*time.Hour), l}
		if e := estimatePoolWith(ls, "", poolNow, p); e.Value != 10 {
			t.Errorf("age %v, deficit %v: %v, want 10", poolNow.Sub(l.Indexed), l.Cmp.Deficit, e.Value)
		}
	}
}

// A4: with no listing within one unit the weights are exp(−((D+P)/h)²), h
// the smallest D + P: the nearest listings share the weight. Support stays
// at h = 1. A pool with a listing within one unit is unchanged.
func TestPoolBandwidthFollowsNearest(t *testing.T) {
	p := rulesOff()
	p.AdaptiveBandwidth = true
	// The nearest (D+P 2) asks 1000, the next (2.5) asks 10 (neither within
	// EqualDeficit, so no equal cap): at h = 1 the
	// nearest holds 90 % of the weight and sets the thin quantile; at h = 2
	// the cheaper one holds 36 %.
	ls := func() []Listing { return []Listing{cl(1000, 0.3, 1.7, 3*time.Hour), cl(10, 0.3, 2.2, 3*time.Hour)} }
	e0 := estimatePoolWith(ls(), "", poolNow, rulesOff())
	e := estimatePoolWith(ls(), "", poolNow, p)
	if e0.Sets != 0 || e.Sets != 1 || e.Value >= e0.Value {
		t.Errorf("h = 1: sets %d at %v; adaptive: sets %d at %v", e0.Sets, e0.Value, e.Sets, e.Value)
	}
	if math.Abs(e.Support-e0.Support) > 1e-12 || math.Abs(e0.Support-(math.Exp(-4)+math.Exp(-6.25))) > 1e-12 {
		t.Errorf("support %v and %v, want both at h = 1", e.Support, e0.Support)
	}
	within := func() []Listing {
		return []Listing{cl(1000, 0, 0.9, 3*time.Hour), cl(10, 0, 2.5, 3*time.Hour), cl(50, 0.2, 0.5, 3*time.Hour)}
	}
	if a, b := estimatePoolWith(within(), "", poolNow, rulesOff()), estimatePoolWith(within(), "", poolNow, p); a.Value != b.Value || a.Sets != b.Sets {
		t.Errorf("a listing within one unit: %v vs %v", a.Value, b.Value)
	}
}

// comparedPool is a pool rebuilt from the "compared" list of a saved
// --json result (testdata/compared_pools; ids dropped): each listing's
// price, deficit, surplus, listing-only units, units and index time. No
// item details, so a weapon's DPS term is not separated (one slope).
type comparedPool struct {
	File, Class, Fate string
	Ask               float64 `json:"ask_divine"`
	Now               time.Time
	Saved             float64 `json:"saved_estimate_divine"`
	Listings          []struct {
		Divine, Deficit, Surplus, Extra, Units float64
		Indexed                                time.Time
	}
}

func loadComparedPool(t *testing.T, name string) (comparedPool, []Listing) {
	t.Helper()
	var cp comparedPool
	b, err := os.ReadFile(filepath.Join("testdata", "compared_pools", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &cp); err != nil {
		t.Fatal(err)
	}
	var ls []Listing
	for _, l := range cp.Listings {
		ls = append(ls, Listing{Amount: l.Divine, Currency: "divine", Divine: l.Divine, Status: ListingUsed, Indexed: l.Indexed,
			Cmp: &Comparison{Deficit: l.Deficit, Surplus: l.Surplus, Score: l.Surplus - l.Deficit, ListingOnly: l.Extra, Units: l.Units}})
	}
	return cp, ls
}

// B1: a corrupted item's properties are compared at its own quality: the
// probe's corrupted 0 %-quality bows (testdata/corrupted_quality) read the
// trade site's own extended.pdps, the user's corrupted bow is not scaled,
// and the 20 %-quality note is empty when the user's item is corrupted.
func TestCorruptedQualityAsIsSummaries(t *testing.T) {
	var probe struct {
		Result []struct {
			Item json.RawMessage
		}
	}
	b, err := os.ReadFile(filepath.Join("testdata", "corrupted_quality", "cq_bow_q0.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &probe); err != nil {
		t.Fatal(err)
	}
	if len(probe.Result) != 10 {
		t.Fatalf("%d listings", len(probe.Result))
	}
	for i, r := range probe.Result {
		var d trade.ItemDetails
		if err := json.Unmarshal(r.Item, &d); err != nil {
			t.Fatal(err)
		}
		var ext struct {
			Extended struct{ PDPS float64 }
		}
		json.Unmarshal(r.Item, &ext)
		s := listedItemSummaryWith(d, nil, nil, "Bows")
		if got := summaryProp(s, PropPhysicalDPS); math.Abs(got-ext.Extended.PDPS) > 0.05 || !d.Corrupted {
			t.Errorf("listing %d: physical DPS %.2f, the site's %.2f", i, got, ext.Extended.PDPS)
		}
	}
	bow := func(corrupted bool) *ItemSummary {
		it := &parser.Item{Class: "Bows", Rarity: parser.RarityRare, BaseType: "Warmonger Bow", Corrupted: corrupted,
			Properties: map[string]float64{"Physical Damage": 241.5, "Attacks per Second": 1.35}}
		return mineSummaryWith(it, nil, nil)
	}
	if got := summaryProp(bow(true), "Physical Damage"); got != 241.5 {
		t.Errorf("corrupted bow: physical damage %v, want 241.5 (as it is)", got)
	}
	if got := summaryProp(bow(false), "Physical Damage"); math.Abs(got-241.5*1.2) > 1e-9 {
		t.Errorf("bow: physical damage %v, want %v (at 20 %%)", got, 241.5*1.2)
	}
	if c := compareIn("Bows", bow(true), bow(true)); c.Note != "" {
		t.Errorf("corrupted: note %q, want none", c.Note)
	}
	if c := compareIn("Bows", bow(false), bow(false)); c.Note != QualityNote {
		t.Errorf("uncorrupted: note %q, want the quality note", c.Note)
	}
}

// summaryProp is s's property name (0 without it).
func summaryProp(s *ItemSummary, name string) float64 {
	v, _ := propValue(s, name)
	return v
}

// The recorded pools of three live checks, rebuilt from the "compared" lists of their saved
// results (testdata/compared_pools, ids dropped). The baseline estimator priced Rapture Roar
// (sold for 0.065 divine) at 284 divine and Bramble Cry (listed at 0.031) at 13; the clearly
// better listing (A2) bounds both. Apocalypse Spell's four listings (support 0.08) hold no
// bound; what changes for it is that its pool no longer ends the climb (A1).
func TestRecordedPoolsResembleTheItem(t *testing.T) {
	for _, c := range []struct {
		name     string
		max, old float64 // the bound now; the baseline estimate is above it
	}{
		{"warstaff_dps__01_Rapture_Roar", 10, 284},
		{"warstaff_600__01_Bramble_Cry", 1, 13},
	} {
		cp, ls := loadComparedPool(t, c.name)
		old := estimatePoolWith(slices.Clone(ls), cp.Class, cp.Now, rulesOff())
		e := estimatePoolWith(ls, cp.Class, cp.Now, defaultParams())
		if old.Value <= c.max || math.Abs(old.Value-c.old) > 1 {
			t.Errorf("%s: round 11's estimate %v, want about %v (above %v)", c.name, old.Value, c.old, c.max)
		}
		if e.Value > c.max || e.Better < 0 || e.Basis != BasisBelow || e.Confidence != ConfidenceLow {
			t.Errorf("%s: %+v, want at most %v from the clearly better listing", c.name, e, c.max)
		}
		if e.Support >= MinPricedSupport && c.name == "warstaff_dps__01_Rapture_Roar" {
			t.Errorf("%s: support %v ends the climb", c.name, e.Support)
		}
	}
	cp, ls := loadComparedPool(t, "warstaff_dps__12_Apocalypse_Spell")
	if e := estimatePoolWith(ls, cp.Class, cp.Now, defaultParams()); e.Support >= MinPricedSupport || e.Value < 4 {
		t.Errorf("Apocalypse Spell: support %v (want below %v: the climb goes on), value %v", e.Support, MinPricedSupport, e.Value)
	}
}

// A2 in a check: the clearly better listing sets the headline, the basis is
// "below", the confidence low, and the caution names its price in the
// headline's unit.
func TestRunBetterListingCaution(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "fire:3")
	ls := newLadderSetup(t, nil)
	ls.clock.now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	now := ls.clock.Now()
	// Four like the user's at 3 divine, one without the spell damage but
	// with five more stats at 2 (D 0.85, P 2.5), listed 5 h ago.
	a := join(listed(4, div(3), ladderListed("dmg", "spell", "fire")), listed(1, div(2), ladderListed("dmg", "fire", "rar", "crit", "attack", "cast", "cold")))
	a.indexed = []time.Time{now, now, now, now, now.Add(-5 * time.Hour)}
	ls.answers = map[string]searchAnswer{exactKey: a}
	res, _, _ := ls.run(t, context.Background(), item, m)
	// The sentence is the bound's, not a caution.
	if want := "A clearly better item is listed at 2 divine."; res.BoundKind != BoundBetter || res.BoundReason != want || len(res.Cautions) != 0 {
		t.Errorf("bound %q %q, cautions %q; want %q only as the bound", res.BoundKind, res.BoundReason, res.Cautions, want)
	}
	if res.Headline != (Amount{Value: 2, Unit: UnitDivine}) || res.Basis != BasisBelow || res.Confidence != ConfidenceLow {
		t.Errorf("headline %v, basis %q, confidence %s", res.Headline, res.Basis, res.Confidence)
	}
	for _, l := range res.Compared {
		if l.Sets != (l.Divine == 2) {
			t.Errorf("listing at %v sets %v", l.Divine, l.Sets)
		}
	}
}

// ---- sockets above the class maximum ----

// Sockets is the plain count on both sides; a socket above the class
// maximum is worth SocketUnits, in the comparison (a Sockets row, surplus
// or deficit), the units and the drivers; at or below the maximum nothing.
func TestExtraSocketsInTheComparison(t *testing.T) {
	if SocketUnits != 1.5 {
		t.Fatalf("SocketUnits %v", SocketUnits)
	}
	suit := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "chest_victory_suit_corrupted_3s.txt"))
	mine := mineSummaryWith(suit, snapshotStats(t), nil)
	if mine.Sockets != 3 {
		t.Fatalf("mine: %d sockets", mine.Sockets)
	}
	listing := func(sockets int) *ItemSummary {
		var socks []any
		for range sockets {
			socks = append(socks, map[string]any{"group": 0, "type": "rune"})
		}
		b, _ := json.Marshal(map[string]any{"name": "N", "baseType": "Flowing Raiment", "rarity": "Rare", "ilvl": 76, "corrupted": true,
			"sockets": socks, "properties": []any{map[string]any{"name": "[EnergyShield|Energy Shield]", "values": []any{[]any{"422", 1}}}}})
		var d trade.ItemDetails
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return listedItemSummaryWith(d, nil, nil, "Body Armours")
	}
	for _, c := range []struct {
		sockets       int
		deficit, plus float64 // the socket term
		row           bool
	}{{3, 0, 0, true}, {2, SocketUnits, 0, true}, {4, 0, SocketUnits, true}} {
		l := listing(c.sockets)
		if l.Sockets != c.sockets {
			t.Fatalf("listing: %d sockets, want %d", l.Sockets, c.sockets)
		}
		base := compareIn("Body Armours", stripSockets(mine), stripSockets(l))
		got := compareIn("Body Armours", mine, l)
		if d, p := got.Deficit-base.Deficit, got.Surplus-base.Surplus; math.Abs(d-c.deficit) > 1e-9 || math.Abs(p-c.plus) > 1e-9 {
			t.Errorf("%d sockets: deficit +%v, surplus +%v; want +%v, +%v", c.sockets, d, p, c.deficit, c.plus)
		}
		row := slices.IndexFunc(got.Props, func(d PropDiff) bool { return d.Name == "Sockets" })
		if row < 0 || got.Props[row].Mine != 3 || got.Props[row].Theirs != float64(c.sockets) {
			t.Errorf("%d sockets: rows %+v", c.sockets, got.Props)
		}
		if extra := float64(trade.ExtraSockets("Body Armours", c.sockets)); math.Abs(got.Units-base.Units-SocketUnits*extra) > 1e-9 {
			t.Errorf("%d sockets: listing units %v, without sockets %v", c.sockets, got.Units, base.Units)
		}
	}
	// The user's drivers: Sockets, 1.5 units.
	ds := driversOf(mine, "Body Armours")
	if i := slices.IndexFunc(ds, func(d Driver) bool { return d.Label == "Sockets" }); i < 0 || ds[i].Units != SocketUnits || ds[i].Amount != "3" {
		t.Errorf("drivers %+v", ds)
	}
	// At the class maximum on both sides: no row, no units.
	two := *suit
	two.RuneSockets = 2
	m2 := mineSummaryWith(&two, snapshotStats(t), nil)
	c := compareIn("Body Armours", m2, listing(2))
	if slices.ContainsFunc(c.Props, func(d PropDiff) bool { return d.Name == "Sockets" }) || c.Units != compareIn("Body Armours", stripSockets(m2), stripSockets(listing(2))).Units {
		t.Errorf("two sockets each: %+v", c.Props)
	}
	if slices.ContainsFunc(driversOf(m2, "Body Armours"), func(d Driver) bool { return d.Label == "Sockets" }) {
		t.Error("two sockets: a Sockets driver")
	}
}

// stripSockets is s without sockets.
func stripSockets(s *ItemSummary) *ItemSummary {
	c := *s
	c.Sockets = 0
	return &c
}

// A unique with a socket above its class maximum: its search asks for its sockets; when none is
// listed, one more search with one socket fewer prices it as a floor.
func TestRunUniqueOneSocketFewer(t *testing.T) {
	howl := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "unique_alphas_howl_corrupted_2s.txt"))
	ls := newLadderSetup(t, map[string]searchAnswer{"T total_augment_sockets:2": {}, "T": n(4, div(2))})
	res, s, _ := ls.run(t, context.Background(), howl, fakeMatcher{})
	if q := ls.queries(); !slices.Equal(q, []string{"T total_augment_sockets:2", "T"}) {
		t.Errorf("searches %q", q)
	}
	if len(s.Tried) != 2 || !strings.HasPrefix(s.Tried[1], "with one socket fewer: 4 listings") {
		t.Errorf("tried %q", s.Tried)
	}
	// The floor is a sentence, not a diagnostic: it is the bound's, not a caution.
	if want := "None is listed with 2 sockets: priced from ones with fewer."; res.BoundKind != BoundSearch || res.BoundReason != want || slices.Contains(res.Cautions, want) {
		t.Errorf("bound %q %q, cautions %q", res.BoundKind, res.BoundReason, res.Cautions)
	}
	if s.Estimate.IsZero() {
		t.Errorf("no estimate: %+v", s)
	}
	// Listed with its sockets: one search.
	ls = newLadderSetup(t, map[string]searchAnswer{"T total_augment_sockets:2": n(4, div(6)), "T": n(4, div(2))})
	if _, _, _ = ls.run(t, context.Background(), howl, fakeMatcher{}); len(ls.queries()) != 1 {
		t.Errorf("searches %q", ls.queries())
	}
}

// B4: a Normal or Magic item with quality above 20 % names it among its
// drivers; at 20 % or on a rare, no such line.
func TestQualityAboveTwentyDriver(t *testing.T) {
	for _, c := range []struct {
		rarity  string
		quality int
		want    bool
	}{{"Normal", 27, true}, {"Magic", 21, true}, {"Normal", 20, false}, {"Rare", 27, false}} {
		s := &ItemSummary{BaseType: "Flowing Raiment", Rarity: c.rarity, Quality: c.quality, Props: []ItemProp{{"Energy Shield", 150}}}
		ds := driversOf(s, "Body Armours")
		i := slices.IndexFunc(ds, func(d Driver) bool { return d.Label == "Quality above 20%" })
		if (i >= 0) != c.want || (i >= 0 && ds[i].Amount != fmt.Sprintf("%d%%", c.quality)) {
			t.Errorf("%s at %d %%: drivers %+v", c.rarity, c.quality, ds)
		}
	}
}

// B5 (addendum): the trade site's "Unknown item base type" is said plainly
// in the trade source's note; the error stays for --debug.
func TestRunUnknownBaseTypeNote(t *testing.T) {
	api := newFakeAPI(t)
	api.searchErr, api.errMessage = http.StatusBadRequest, "Unknown item base type"
	item := rareHelmet()
	item.BaseType = "Exceptional Archon Crown"
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	s := res.Sources[0]
	if want := `the trade site does not know the base type "Exceptional Archon Crown"`; s.Note != want || !errors.Is(s.Err, trade.ErrBadQuery) {
		t.Errorf("note %q (err %v), want %q", s.Note, s.Err, want)
	}
	// Any other rejection as before.
	api = newFakeAPI(t)
	api.searchErr = http.StatusBadRequest
	if s := Run(context.Background(), rareHelmet(), opts(), api.deps(t, t.TempDir()), nil).Sources[0]; s.Note != "query rejected: Invalid query" {
		t.Errorf("note %q", s.Note)
	}
}

// ---- tablets ----

// A tablet's uses remaining on both sides; a listing with u′ uses against
// the user's u is compared at ask × u/u′, a fixed term outside the units
// (D and P do not see it); a Uses remaining row.
func TestTabletUsesInThePrice(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	m := snapshotStats(t)
	mine := mineSummaryWith(tab, m, nil)
	if mine.Uses != 17 {
		t.Fatalf("mine: %d uses", mine.Uses)
	}
	listing := func(uses int) *ItemSummary {
		b, _ := json.Marshal(map[string]any{"name": "N", "baseType": "Delirium Precursor Tablet", "rarity": "Rare", "ilvl": 80, "corrupted": true,
			"implicitMods": []any{map[string]any{"description": fmt.Sprintf("Adds a Mirror of Delirium to a Map \n%d uses remaining", uses),
				"domain": "implicit", "hash": "stat.implicit.stat_3879011313"}}})
		var d trade.ItemDetails
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		return listedItemSummaryWith(d, m, nil, "Tablet")
	}
	l10, l17 := listing(10), listing(17)
	if l10.Uses != 10 {
		t.Fatalf("listing: %d uses", l10.Uses)
	}
	c10, c17 := compareIn("Tablet", mine, l10), compareIn("Tablet", mine, l17)
	if math.Abs(c10.UsesTerm-math.Log10(17.0/10)) > 1e-12 || c17.UsesTerm != 0 {
		t.Errorf("uses terms %v, %v", c10.UsesTerm, c17.UsesTerm)
	}
	if c10.Deficit != c17.Deficit || c10.Surplus != c17.Surplus || c10.Units != c17.Units {
		t.Errorf("the uses move D/P/units: %+v vs %+v", c10, c17)
	}
	if i := slices.IndexFunc(c10.Props, func(d PropDiff) bool { return d.Name == "Uses remaining" }); i < 0 || c10.Props[i].Mine != 17 || c10.Props[i].Theirs != 10 {
		t.Errorf("rows %+v", c10.Props)
	}
	// The pool: four like the user's at 1 divine with 10 uses each price a
	// 17-use tablet at 1.7.
	var ls []Listing
	for range 4 {
		l := cl(1, 0, 0, 3*time.Hour)
		l.Cmp.UsesTerm = math.Log10(17.0 / 10)
		ls = append(ls, l)
	}
	if e := pool(ls); math.Abs(e.Value-1.7) > 1e-9 {
		t.Errorf("pool %v, want 1.7", e.Value)
	}
	// Not a tablet: no uses, no row, no term.
	if s := mineSummaryWith(parsePath(t, filepath.Join("..", "trade", "testdata", "items", "chest_victory_suit_2s.txt")), m, nil); s.Uses != 0 {
		t.Errorf("body armour: %d uses", s.Uses)
	}
}

// m-G1: labels are joined one way everywhere, "and" before the last, "minor stats" included.
func TestLabelsJoinWithAnd(t *testing.T) {
	for _, c := range []struct {
		labels []string
		want   string
	}{
		{[]string{"A"}, "A"}, {[]string{"A", "B"}, "A and B"}, {[]string{"A", "B", "C"}, "A, B and C"},
		{[]string{"A", "B", "C", "D", "E"}, "A, B, C and 2 more"},
	} {
		if got := labelList(c.labels); got != c.want {
			t.Errorf("labelList(%q) = %q, want %q", c.labels, got, c.want)
		}
	}
	fs := func(dropped, minor []string) *trade.FallbackSearch {
		return &trade.FallbackSearch{Kind: trade.FallbackDrop, Kept: []string{"K"}, Dropped: dropped, DroppedMinor: minor}
	}
	for _, c := range []struct {
		f    *trade.FallbackSearch
		want string
	}{
		{fs([]string{"A", "m1", "m2"}, []string{"m1", "m2"}), "A and minor stats"},
		{fs([]string{"A", "B", "m1", "m2"}, []string{"m1", "m2"}), "A, B and minor stats"},
		{fs([]string{"A", "B", "C", "D", "m1", "m2"}, []string{"m1", "m2"}), "A, B, C, 1 more and minor stats"},
		{fs([]string{"A", "m1"}, []string{"m1"}), "A and m1"},
	} {
		if got, _ := droppedText(c.f); got != c.want {
			t.Errorf("droppedText(%q) = %q, want %q", c.f.Dropped, got, c.want)
		}
	}
}

// staffGame is fakeLookup knowing the quarterstaves' category.
type staffGame struct{ fakeLookup }

func (staffGame) Category(class string) string {
	return map[string]string{"Quarterstaves": "weapon.warstaff", "Helmets": "armour.helmet"}[class]
}

// The dry run's plan is the climb's: on Bramble Cry (all ladder stats minor, a DPS total) the
// core keeps no stat, and when no search finds anything the climb sends exactly the planned
// near, short, core and loose searches, in that order.
func TestPlannedLadderIsTheClimb(t *testing.T) {
	item := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "warstaff_bramble_cry.txt"))
	l := trade.BuildQueryWith(item, snapshotStats(t), staffGame{}, nil).Ladder
	if l == nil || !l.HasTotals() {
		t.Fatal("Bramble Cry: no ladder with a DPS total")
	}
	for _, s := range l.Stats() {
		if !s.Minor {
			t.Fatalf("Bramble Cry: %q is not minor", s.Label)
		}
	}
	planned := PlannedLadder(l)
	i := slices.IndexFunc(planned, func(s PlannedSearch) bool { return s.Step == "core" })
	if i < 0 || len(planned[i].Search.Kept) != 0 {
		t.Fatalf("core %+v, want it to keep no stat", planned)
	}
	// The helmet of TestPlannedLadder: nothing found anywhere.
	h, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "acc:1", "lph:1")
	h.Properties = map[string]float64{"Energy Shield": 100}
	ls := newLadderSetup(t, map[string]searchAnswer{})
	ls.run(t, context.Background(), h, m)
	var want []string
	for _, s := range PlannedLadder(trade.BuildQueryWith(h, m, fakeLookup{}, nil).Ladder) {
		if s.Step != "near at 90 %" && !strings.HasPrefix(s.Step, "tighten") {
			want = append(want, ladderKey(s.Search.Search.Query))
		}
	}
	if got := ls.queries()[1:]; !slices.Equal(got, want) {
		t.Errorf("sent %q\nplanned %q", got, want)
	}
}

// m-G2: a planned search that repeats an earlier one says so.
func TestPlannedLadderMarksRepeats(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2")
	planned := PlannedLadder(trade.BuildQueryWith(item, m, fakeLookup{}, nil).Ladder)
	seen := map[string]string{}
	repeats := 0
	for _, s := range planned {
		k := ladderKey(s.Search.Search.Query) + "|" + string(s.Search.Kind)
		if first, ok := seen[k]; ok {
			repeats++
			if s.Repeats != first {
				t.Errorf("%s repeats %s, marked %q", s.Step, first, s.Repeats)
			}
		} else if s.Repeats != "" {
			t.Errorf("%s marked as repeating %q", s.Step, s.Repeats)
		} else {
			seen[k] = s.Step
		}
	}
	if repeats == 0 {
		t.Errorf("no repeated search in %+v", planned)
	}
}

// tabletGame is fakeLookup knowing the tablets' category.
type tabletGame struct{ fakeLookup }

func (tabletGame) Category(class string) string {
	return map[string]string{"Tablet": "map.tablet"}[class]
}

// C: a tablet's ladder searches keep its base type, so their tried labels
// and notes do not speak of other bases.
func TestTabletLadderWords(t *testing.T) {
	tab := parsePath(t, filepath.Join("..", "trade", "testdata", "items", "tablet_planar_challenge.txt"))
	l := trade.BuildQueryWith(tab, snapshotStats(t), tabletGame{}, nil).Ladder
	if l == nil {
		t.Fatal("no ladder")
	}
	for _, s := range PlannedLadder(l) {
		if s.Search.Search.Query.Type == "" {
			t.Errorf("%s: no base type", s.Step)
		}
		for _, w := range []string{s.What, kindNote(s.Search)} {
			if strings.Contains(w, "base") {
				t.Errorf("%s: %q speaks of bases", s.Step, w)
			}
		}
	}
}
