package price

import (
	"encoding/json"
	"flag"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"pricerth/internal/modvalue"
)

var updatePools = flag.Bool("update", false, "rewrite testdata/pools/golden.json")

// poolFile is a pool recorded from the live trade site: the user's item and
// every listing found for it (no seller data). Properties are raw values;
// roles are from an older build.
type poolFile struct {
	Name     string
	Class    string
	Mine     ItemSummary
	Listings []struct {
		ID       string
		Amount   float64
		Currency string
		Divine   float64
		AgeHours float64
		Search   string
		Item     ItemSummary
	}
}

// poolGolden is what the estimator makes of a pool, rounded for the golden
// file.
type poolGolden struct {
	Value, Low, High, Support, Slope float64
	Like, Used                       int
	Basis                            Basis
	Confidence                       Confidence
	Reason                           string
	Caution                          string `json:",omitempty"` // the stuck-listing caution
	// BoundReason is the sentence of a clearly better listing that bounds the estimate:
	// Result.BoundReason, not a caution.
	BoundReason string `json:",omitempty"`
}

// loadPool reads a pool file and makes its items what the current build
// makes of a live item: roles from the default rules for the pool's class,
// properties at 20 % quality; listings once each by id.
func loadPool(t *testing.T, path string) (class string, mine *ItemSummary, listings []Listing) {
	return loadPoolWith(t, path, modvalue.Default())
}

// asLive makes a recorded item what the current build makes of a live one:
// roles from rules for class, properties at 20 % quality, InProps; the
// user's item (mine) also gets the rules' open-slot value.
func asLive(s *ItemSummary, class string, rules *modvalue.Rules, mine bool) {
	for i := range s.Mods {
		s.Mods[i].Role = rules.Role(class, s.Mods[i].Text)
	}
	if !s.Corrupted { // a corrupted item's are as they are (B1)
		atFullQuality(s.Props, s.Quality)
	}
	markLines(s, class)
	s.OpenSlotValue = 0
	if mine {
		s.OpenSlotValue = rules.OpenSlotValue
	}
}

// loadPoolWith is loadPool with the mod rules (roles and open-slot value).
func loadPoolWith(t *testing.T, path string, rules *modvalue.Rules) (class string, mine *ItemSummary, listings []Listing) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f poolFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	mine = &f.Mine
	asLive(mine, f.Class, rules, true)
	seen := map[string]bool{}
	for _, l := range f.Listings {
		if seen[l.ID] {
			continue
		}
		seen[l.ID] = true
		item := l.Item
		asLive(&item, f.Class, rules, false)
		listings = append(listings, Listing{ID: l.ID, Amount: l.Amount, Currency: l.Currency, Divine: l.Divine,
			Indexed: poolNow.Add(-time.Duration(l.AgeHours * float64(time.Hour))), Item: &item})
	}
	return f.Class, mine, listings
}

// poolBounds are the six recorded pools (estimator spec 8.7) with sanity
// bounds in divine from what happened to the items (not tuned), and the
// confidence each must get ("" = not asserted).
var poolBounds = map[string]struct {
	low, high float64
	conf      Confidence
}{
	"skull_whorl":                {3, 15, ConfidenceLow},
	"ring_phoenix_eye":           {0.02, 0.2, ""},
	"ring_dusk_circle":           {0.2, 3, ""},
	"belt_ghoul_harness":         {0.09, 0.45, ConfidenceHigh},
	"amulet_oblivion_collar":     {9, 45, ""},
	"chest_pandemonium_carapace": {1.5, 12, ConfidenceHigh},
}

// poolNames are the pools in a fixed order.
var poolNames = []string{"amulet_oblivion_collar", "belt_ghoul_harness", "chest_pandemonium_carapace",
	"ring_dusk_circle", "ring_phoenix_eye", "skull_whorl"}

// TestRealPools prices the six recorded pools (estimator spec 8.7): each
// estimate within its sanity bounds and Low ≤ Value ≤ High, and the exact
// numbers as frozen in testdata/pools/golden.json (go test -run TestRealPools
// -update writes it).
func TestRealPools(t *testing.T) {
	got := map[string]poolGolden{}
	for _, name := range poolNames {
		class, mine, ls := loadPool(t, filepath.Join("testdata", "pools", name+".json"))
		for i := range ls {
			c := compareIn(class, mine, ls[i].Item)
			ls[i].Cmp = &c
		}
		e := estimatePoolWith(ls, class, poolNow, defaultParams())
		g := poolGolden{Value: round6(e.Value), Low: round6(e.Low), High: round6(e.High), Support: round6(e.Support),
			Slope: round6(e.Slope), Like: e.Like, Used: e.Used, Basis: e.Basis, Confidence: e.Confidence, Reason: e.Reason}
		if e.Stuck >= 0 {
			g.Caution = stuckCaution(ls[e.Stuck].Indexed, poolNow, Amount{Value: ls[e.Stuck].Divine, Unit: UnitDivine})
		}
		if e.Better >= 0 {
			g.BoundReason = betterCaution(Amount{Value: ls[e.Better].Divine, Unit: UnitDivine})
		}
		got[name] = g
		t.Logf("%-28s %7.3f div [%.3f–%.3f] S %.2f b %.2f like %d used %d %s %s %q %s%s", name, e.Value, e.Low, e.High,
			e.Support, e.Slope, e.Like, e.Used, e.Basis, e.Confidence, e.Reason, g.BoundReason, g.Caution)
		if e.Value <= 0 {
			t.Errorf("%s: value %v", name, e.Value)
		}
		checkRange(t, name, ls, e)
		b := poolBounds[name]
		if e.Value < b.low || e.Value > b.high {
			t.Errorf("%s: %.4f divine, outside its bounds %v–%v", name, e.Value, b.low, b.high)
		}
		if b.conf != "" && e.Confidence != b.conf {
			t.Errorf("%s: confidence %q, want %q", name, e.Confidence, b.conf)
		}
	}
	golden := filepath.Join("testdata", "pools", "golden.json")
	if *updatePools {
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (go test -run TestRealPools -update writes it)", err)
	}
	var want map[string]poolGolden
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for _, n := range poolNames {
		if got[n] != want[n] {
			t.Errorf("%s:\n got %+v\nwant %+v", n, got[n], want[n])
		}
	}
	if len(want) != len(poolNames) {
		t.Errorf("golden.json has %d pools, want %d", len(want), len(poolNames))
	}
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

// Profiles take the slot weight and the role lists from the rules a check
// uses: another slot weight and a user pattern making the built-in minor
// Mana Regeneration normal change the amulet's estimate, and the default
// rules are untouched.
func TestPoolRulesAreAValue(t *testing.T) {
	path := filepath.Join("testdata", "pools", "amulet_oblivion_collar.json")
	estimate := func(rules *modvalue.Rules) (poolEstimate, *ItemSummary) {
		class, mine, ls := loadPoolWith(t, path, rules)
		for i := range ls {
			c := compareIn(class, mine, ls[i].Item)
			ls[i].Cmp = &c
		}
		return estimatePoolWith(ls, class, poolNow, defaultParams()), mine
	}
	base, mine := estimate(modvalue.Default())
	if mine.OpenSlotValue != modvalue.DefaultOpenSlotValue || mine.Mods[0].Role != modvalue.Minor {
		t.Fatalf("default rules: slot %v, %q is %v", mine.OpenSlotValue, mine.Mods[0].Text, mine.Mods[0].Role)
	}
	rules, warnings := modvalue.NewFromLists(modvalue.Lists{Normal: []string{"#% increased Mana Regeneration Rate"}, OpenSlotValue: 0.5})
	if len(warnings) > 0 {
		t.Fatal(warnings)
	}
	other, mine := estimate(rules)
	if mine.OpenSlotValue != 0.5 || mine.Mods[0].Role != modvalue.Normal {
		t.Fatalf("other rules: slot %v, %q is %v", mine.OpenSlotValue, mine.Mods[0].Text, mine.Mods[0].Role)
	}
	if other.Value <= 2*base.Value || other.Support >= base.Support {
		t.Errorf("other rules: %+v, default %+v", other, base)
	}
	if again, _ := estimate(modvalue.Default()); again != base {
		t.Errorf("default rules changed: %+v, was %+v", again, base)
	}
}

// checkRange checks a pool's range against its own computation here: Low and High are the
// weighted lowQuantile and highQuantile of the listings' adjusted asks (the correction within ±
// MaxCorrection; the cap candidates about to sell without weight), widened to take in the value
// (the old check, Low ≤ Value ≤ High, held by construction).
func checkRange(t *testing.T, name string, ls []Listing, e poolEstimate) {
	t.Helper()
	type adjusted struct {
		ask, w, price float64
		cap           bool
		age           time.Duration
	}
	var as []adjusted
	for _, l := range ls {
		if !inPool(l) {
			continue
		}
		c := l.Cmp
		corr := max(-MaxCorrection, min(MaxCorrection, e.Slope*(c.Surplus-c.Deficit)))
		age := time.Duration(-1) // no age: never fresh
		if !l.Indexed.IsZero() && poolNow.Sub(l.Indexed) >= -MaxClockSkew {
			age = max(0, poolNow.Sub(l.Indexed))
		}
		as = append(as, adjusted{ask: l.Divine / math.Pow(10, corr), w: math.Exp(-math.Pow(c.Deficit+c.Surplus, 2)), price: l.Divine,
			cap: c.Deficit <= EqualDeficit+unitEpsilon, age: age})
	}
	// The fresh cap candidates, cheapest first.
	sort.SliceStable(as, func(i, j int) bool { return as[i].price < as[j].price })
	var caps []int
	for i, a := range as {
		if a.cap {
			caps = append(caps, i)
		}
	}
	for len(caps) >= 2 && as[caps[0]].age >= 0 && as[caps[0]].age < FreshAge && as[caps[0]].price < FreshFactor*as[caps[1]].price {
		as[caps[0]].w = 0
		caps = caps[1:]
	}
	total := 0.0
	for _, a := range as {
		total += a.w
	}
	sort.SliceStable(as, func(i, j int) bool { return as[i].ask < as[j].ask })
	quantile := func(q float64) float64 {
		run := 0.0
		for _, a := range as {
			if run += a.w; run >= q*total*(1-1e-12) {
				return a.ask
			}
		}
		return as[len(as)-1].ask
	}
	near := func(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }
	if want := math.Min(quantile(lowQuantile), e.Value); !near(e.Low, want) {
		t.Errorf("%s: low %v, want %v", name, e.Low, want)
	}
	want := math.Max(quantile(highQuantile), e.Value)
	// The cheapest clearly better listing that is not fresh bounds High (and the value).
	better := math.Inf(1)
	for _, l := range ls {
		if !inPool(l) {
			continue
		}
		c := l.Cmp
		age, ok := listingAge(l.Indexed, poolNow)
		if c.Deficit <= CloseDeficit+unitEpsilon && c.Surplus-c.Deficit >= BetterMargin-unitEpsilon && !(ok && age < FreshAge) {
			better = math.Min(better, l.Divine)
		}
	}
	if better < want {
		want = math.Max(better, e.Value)
	}
	if !near(e.High, want) {
		t.Errorf("%s: high %v, want %v", name, e.High, want)
	}
}
