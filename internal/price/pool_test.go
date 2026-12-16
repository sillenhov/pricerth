package price

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"
)

// poolNow is the fixed "now" of the pool tests (no test reads the clock).
var poolNow = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

// cl is a compared listing priced at price divine, with deficit d and surplus
// p, listed age ago.
func cl(price, d, p float64, age time.Duration) Listing {
	return Listing{Amount: price, Currency: "divine", Divine: price, Indexed: poolNow.Add(-age),
		Cmp: &Comparison{Deficit: d, Surplus: p, Score: p - d}}
}

// same is n listings like the user's item (D = P = 0) at price.
func same(n int, price float64) []Listing {
	var ls []Listing
	for range n {
		ls = append(ls, cl(price, 0, 0, time.Hour))
	}
	return ls
}

func pool(ls []Listing) poolEstimate { return estimatePoolWith(ls, "", poolNow, defaultParams()) }

func TestWeightedQuantile(t *testing.T) {
	vs := []float64{3, 1, 5, 2, 4}
	ws := []float64{1, 1, 1, 1, 1}
	if i := weightedQuantile(vs, ws, 0.3); vs[i] != 2 {
		t.Errorf("equal weights q 0.3 = %v, want 2", vs[i])
	}
	ws[2] = 3 // the weight on 5
	if i := weightedQuantile(vs, ws, 0.5); vs[i] != 4 {
		t.Errorf("weight on 5 tripled, q 0.5 = %v, want 4", vs[i])
	}
	if i := weightedQuantile(vs, ws, 1); vs[i] != 5 {
		t.Errorf("q 1 = %v, want 5", vs[i])
	}
}

func TestSlope(t *testing.T) {
	line := func(n int, perUnit float64) (units, prices []float64) {
		for i := range n {
			units = append(units, float64(i))
			prices = append(prices, math.Pow(10, perUnit*float64(i)))
		}
		return units, prices
	}
	// slope is fitSlope that also checks the fitted flag: false exactly when
	// the slope is SlopeThin for too few listings or no spread.
	slope := func(what string, u, p []float64, ps estParams, fitted bool) float64 {
		b, ok := fitSlope(u, p, ps)
		if ok != fitted {
			t.Errorf("%s: fitted %v, want %v", what, ok, fitted)
		}
		return b
	}
	u, p := line(7, 1.2)
	if b := slope("7 listings", u, p, defaultParams(), false); b != SlopeThin {
		t.Errorf("7 listings: slope %v, want SlopeThin %v", b, SlopeThin)
	}
	u, p = line(8, 1.2)
	if b := slope("8 listings", u, p, defaultParams(), true); !approx(b, 1.2) {
		t.Errorf("8 listings: slope %v, want 1.2", b)
	}
	u, p = line(10, 3)
	if b := slope("steep", u, p, defaultParams(), true); b != SlopeMax {
		t.Errorf("steep: slope %v, want %v", b, SlopeMax)
	}
	u, p = line(10, 0.1)
	if b := slope("flat", u, p, defaultParams(), true); !approx(b, 0.1) {
		t.Errorf("flat: slope %v, want 0.1", b)
	}
	u, p = line(10, -0.5)
	if b := slope("falling", u, p, defaultParams(), true); b != SlopeMin {
		t.Errorf("falling: slope %v, want %v", b, SlopeMin)
	}
	u, p = line(10, 1)
	for i := range u {
		u[i] = 2
	}
	if b := slope("no spread", u, p, defaultParams(), false); b != SlopeThin {
		t.Errorf("no spread: slope %v, want SlopeThin %v", b, SlopeThin)
	}
	u, p = line(8, 1)
	for i := range u {
		u[i] = 1.5
	}
	if b := slope("8 listings, no spread", u, p, defaultParams(), false); b != SlopeThin {
		t.Errorf("8 listings, no spread: slope %v, want SlopeThin %v", b, SlopeThin)
	}
	thin := defaultParams()
	thin.SlopeThin = 0.1
	if u, p := line(7, 1.2); slope("thin parameter", u, p, thin, false) != 0.1 {
		t.Error("fitSlope ignores estParams.SlopeThin")
	}
}

// Spec 9.5: the live quarterstaff of 9.4, six comparables and none like it
// (prices in divine, D, P). With a slope of 1 every correction reached its
// bound and the estimate was 3.99; with SlopeThin it is 2.51.
func TestPoolThinQuarterstaff(t *testing.T) {
	ls := []Listing{
		cl(0.1485, 1.318, 2.600, 3*time.Hour), cl(1.0, 1.171, 2.400, 4*time.Hour), cl(1.0, 1.195, 1.462, 5*time.Hour),
		cl(2.0, 0.887, 0.400, 6*time.Hour), cl(2.0, 0.831, 0.435, 7*time.Hour), cl(2.0, 1.108, 0.865, 8*time.Hour),
	}
	e := pool(slices.Clone(ls))
	if math.Abs(e.Value-2.51) > 0.03 || e.Confidence != ConfidenceLow || e.Basis != BasisSimilar || e.Slope != SlopeThin {
		t.Errorf("quarterstaff: %.4f (slope %v) %s %s, want 2.51 ± 0.03, low, similar", e.Value, e.Slope, e.Confidence, e.Basis)
	}
	if old := withParams(slices.Clone(ls), func(p *estParams) { p.SlopeThin = 1 }); math.Abs(old.Value-3.99) > 0.03 {
		t.Errorf("with a thin slope of 1 (before revision 5): %.4f, want 3.99", old.Value)
	}
}

func TestQuantileBySupport(t *testing.T) {
	for _, tc := range []struct{ s, want float64 }{
		{1.4, QuantileThin}, {1.5, QuantileThin}, {2.99, QuantileThin}, {3, QuantileMid}, {5.99, QuantileMid},
		{6, QuantileDense}, {9, QuantileDense},
	} {
		if q := quantileFor(tc.s, defaultParams()); q != tc.want {
			t.Errorf("S %v: q %v, want %v", tc.s, q, tc.want)
		}
	}
	if QuantileThin != 0.20 || QuantileMid != 0.30 || QuantileDense != 0.40 || QuantileSupportMid != 3.0 ||
		QuantileSupportDense != 6.0 || SupportMid != 1.5 || SupportDense != 6.0 ||
		EqualDeficit != 0.25 || SlopeMin != 0 || SlopeMax != 1.5 || SlopeMinListings != 8 || SlopeThin != 0.25 ||
		StuckAge != 12*time.Hour || StuckFraction != 0.5 || LikeDistance != 1.0 ||
		MaxCorrection != 0.3 || FreshAge != time.Hour || FreshFactor != 0.5 || SurplusWeight != 1 {
		t.Error("an estimator constant differs from spec 8.5/8.6")
	}
}

func TestPoolCap(t *testing.T) {
	// Four listings like yours at 5 div and one lacking 0.2 units at 3 div:
	// the quantile is 5 div, the cheaper near-equal listing caps it.
	ls := append(same(4, 5), cl(3, 0.2, 0, time.Hour))
	e := pool(ls)
	if !approx(e.Value, 3) || e.Sets != 4 || !ls[4].Sets {
		t.Errorf("cap: value %v, sets %d (%v)", e.Value, e.Sets, ls[4].Sets)
	}
	for i, l := range ls[:4] {
		if l.Sets {
			t.Errorf("listing %d sets too", i)
		}
	}
	// Lacking 0.3 units it is not equal: no cap; Sets is the quantile listing.
	ls = append(same(4, 5), cl(3, 0.3, 0, time.Hour))
	e = pool(ls)
	if !approx(e.Value, 5) || e.Sets < 0 || e.Sets > 3 || !ls[e.Sets].Sets {
		t.Errorf("no cap: value %v, sets %d", e.Value, e.Sets)
	}
}

// When the cap puts the value under the raw 0.10 quantile, Low is the value. One listing lacking
// 0.25 units at 1 div (adjusted ask 10^0.25 = 1.78 div) and nine like yours at 2 div: the raw
// Low is 2 div, the capped value 1 div.
func TestPoolLowClampedUnderCap(t *testing.T) {
	ls := append([]Listing{cl(1, 0.25, 0, time.Hour)}, same(9, 2)...)
	e := pool(ls)
	as, ws := []float64{0.25}, []float64{math.Exp(-0.0625)}
	for range 9 {
		as, ws = append(as, math.Log10(2)), append(ws, 1)
	}
	if raw := math.Pow(10, as[weightedQuantile(as, ws, lowQuantile)]); !approx(raw, 2) {
		t.Fatalf("raw low %v, want 2", raw)
	}
	if !approx(e.Value, 1) || !approx(e.Low, 1) || !approx(e.High, 2) || !ls[0].Sets {
		t.Errorf("value %v, range %v–%v, sets %d", e.Value, e.Low, e.High, e.Sets)
	}
}

// A weighted quantile compares the running weight with a relative tolerance: tiny weights still
// give the middle value.
func TestWeightedQuantileTinyWeights(t *testing.T) {
	vs := []float64{3, 1, 5, 2, 4}
	ws := []float64{1e-15, 1e-15, 1e-15, 1e-15, 1e-15}
	if i := weightedQuantile(vs, ws, 0.5); vs[i] != 3 {
		t.Errorf("q 0.5 = %v, want 3", vs[i])
	}
	if i := weightedQuantile(vs, ws, 0.1); vs[i] != 1 {
		t.Errorf("q 0.1 = %v, want 1", vs[i])
	}
}

// Without weight (every listing far from the user's item) the pool does not price.
func TestPoolWithoutWeight(t *testing.T) {
	e := pool([]Listing{cl(1, 6, 0, time.Hour), cl(2, 0, 7, time.Hour), cl(3, 5, 5, time.Hour)})
	if e.Value != 0 || e.Sets >= 0 || e.Support > 1e-9 {
		t.Errorf("value %v, sets %d, support %v", e.Value, e.Sets, e.Support)
	}
}

// The adjusted ask turns a better or worse listing's price into the user's
// item's: a listing with 0.25 units more at 10 div reads as 10^(1 − 0.25 b)
// div (the correction within MaxCorrection); one listing is a thin pool, so
// b is SlopeThin.
func TestPoolAdjustedAsk(t *testing.T) {
	e := pool([]Listing{cl(10, 0, 0.25, time.Hour)})
	if !approx(e.Value, math.Pow(10, 1-0.25*SlopeThin)) || e.Slope != SlopeThin || e.Used != 1 {
		t.Errorf("one better listing: %+v", e)
	}
	e = pool([]Listing{cl(1, 0.28, 0, time.Hour)}) // above EqualDeficit: no cap
	if !approx(e.Value, math.Pow(10, 0.28*SlopeThin)) {
		t.Errorf("one worse listing: %+v", e)
	}
	if e := pool(nil); e.Value != 0 || e.Sets != -1 || e.Stuck != -1 || e.Confidence != ConfidenceNone {
		t.Errorf("empty pool: %+v", e)
	}
}

func TestPoolLeavesOut(t *testing.T) {
	unpriced := cl(0, 0, 0, time.Hour)
	unpriced.Status = ListingUnpriced
	incomparable := cl(0.001, 2, 0, time.Hour)
	incomparable.Cmp.Incomparable = true
	notCompared := cl(0.001, 0, 0, time.Hour)
	notCompared.Cmp = nil
	e := pool([]Listing{unpriced, incomparable, notCompared, cl(4, 0, 0, time.Hour)})
	if !approx(e.Value, 4) || !approx(e.Support, 1) || e.Sets != 3 {
		t.Errorf("only the comparable priced listing counts: %+v", e)
	}
}

func TestPoolBasis(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ls    []Listing
		basis Basis
		like  int
	}{
		{"one like yours", []Listing{cl(1, 0.5, 0.4, time.Hour), cl(2, 3, 0, time.Hour)}, BasisSimilar, 1},
		{"all better", []Listing{cl(1, 0, 1.2, time.Hour), cl(1, 0.3, 1.5, time.Hour), cl(1, 0, 2, time.Hour),
			cl(1, 0.2, 3, time.Hour), cl(1, 0, 1.1, time.Hour), cl(1, 4, 0, time.Hour)}, BasisBelow, 0},
		{"all worse", []Listing{cl(1, 1.2, 0, time.Hour), cl(1, 2, 0.5, time.Hour)}, BasisAbove, 0},
		{"mixed", []Listing{cl(1, 1.2, 0, time.Hour), cl(1, 0, 1.3, time.Hour)}, BasisSimilar, 0},
	} {
		e := pool(tc.ls)
		if e.Basis != tc.basis || e.Like != tc.like {
			t.Errorf("%s: basis %q like %d, want %q %d", tc.name, e.Basis, e.Like, tc.basis, tc.like)
		}
	}
	// "below" looks at the five listings with the largest weight: a sixth,
	// worse one further away does not count.
	if e := pool([]Listing{cl(1, 0, 1.2, time.Hour), cl(1, 0, 1.2, time.Hour), cl(1, 0, 1.2, time.Hour),
		cl(1, 0, 1.2, time.Hour), cl(1, 0, 1.2, time.Hour), cl(1, 2, 0, time.Hour)}); e.Basis != BasisBelow || e.Used != 5 {
		t.Errorf("sixth listing: %+v", e)
	}
}

func TestPoolConfidence(t *testing.T) {
	far := math.Sqrt(-math.Log(0.3)) // D + P giving weight 0.3
	for _, tc := range []struct {
		name   string
		ls     []Listing
		conf   Confidence
		reason string
		like   int
	}{
		{"S 7", same(7, 1), ConfidenceHigh, "7 listings like yours", 7},
		{"S 3", same(3, 1), ConfidenceMedium, "3 listings like yours", 3},
		{"S 1", same(1, 1), ConfidenceLow, "few listings like yours", 1},
		{"S 0.3", []Listing{cl(1, far, 0, time.Hour)}, ConfidenceLow, "no listing close to yours", 0},
	} {
		e := pool(tc.ls)
		if e.Confidence != tc.conf || e.Reason != tc.reason || e.Like != tc.like {
			t.Errorf("%s: %q %q like %d (S %.2f), want %q %q %d", tc.name, e.Confidence, e.Reason, e.Like, e.Support, tc.conf, tc.reason, tc.like)
		}
	}
	if e := pool(same(2, 1)); e.Reason != "2 listings like yours" {
		t.Errorf("S 2: %q", e.Reason)
	}
	// One listing like yours among far ones: the medium reason in the singular.
	ls := append(same(1, 1), cl(1, 1.05, 0, time.Hour), cl(1, 1.05, 0, time.Hour), cl(1, 1.05, 0, time.Hour))
	if e := pool(ls); e.Confidence != ConfidenceMedium || e.Reason != "1 listing like yours" || e.Used != 1 {
		t.Errorf("one like yours: %q %q used %d (S %.2f)", e.Confidence, e.Reason, e.Used, e.Support)
	}
	// Medium without a listing like yours: "{Listings} similar listings". Six at D 1.05: S 2.0.
	ls = nil
	for range 6 {
		ls = append(ls, cl(1, 1.05, 0, time.Hour))
	}
	if e := pool(ls); e.Confidence != ConfidenceMedium || e.Like != 0 || e.Reason != "6 similar listings" {
		t.Errorf("similar: %q %q like %d (S %.2f)", e.Confidence, e.Reason, e.Like, e.Support)
	}
	if r := confidenceReason(ConfidenceHigh, 0, 1); r != "1 similar listing" {
		t.Errorf("one similar: %q", r)
	}
	// Used without a listing like yours: the ones with weight at least 0.05.
	ls = []Listing{cl(1, far, 0, time.Hour), cl(1, 1.5, 0, time.Hour), cl(1, 2, 0, time.Hour)}
	if e := pool(ls); e.Used != 2 {
		t.Errorf("used: %d, want 2", e.Used)
	}
	if e := pool([]Listing{cl(1, 3, 0, time.Hour)}); e.Used != 1 {
		t.Errorf("used at least 1: %d", e.Used)
	}
}

func TestPoolStuck(t *testing.T) {
	// Three like yours at 1.625 div and one lacking 1 unit at 40 % of that,
	// listed 13 h ago.
	ls := append(same(3, 1.625), cl(0.65, 1.0, 0, 13*time.Hour))
	e := pool(ls)
	if !approx(e.Value, 1.625) || e.Stuck != 3 || !ls[3].Stuck {
		t.Fatalf("stuck: %+v", e)
	}
	if e.Confidence != ConfidenceLow || e.Reason != "a similar item is not selling" { // medium (S 3.37), lowered
		t.Errorf("confidence %q %q, want low", e.Confidence, e.Reason)
	}
	got := stuckCaution(ls[3].Indexed, poolNow, Amount{Value: ls[3].Divine, Unit: UnitDivine})
	if want := "A similar item has sat unsold for 13 h at 0.65 divine."; got != want {
		t.Errorf("caution %q, want %q", got, want)
	}
	ls = append(same(3, 1.625), cl(0.65, 1.0, 0, 11*time.Hour))
	if e := pool(ls); e.Stuck != -1 || ls[3].Stuck || e.Confidence != ConfidenceMedium {
		t.Errorf("11 h: %+v", e)
	}
	// Too far from the user's item, or not cheap enough: not stuck.
	ls = append(same(3, 1.625), cl(0.65, 1.3, 0, 13*time.Hour), cl(0.9, 0.5, 0, 13*time.Hour))
	if e := pool(ls); e.Stuck != -1 {
		t.Errorf("far or dear: %+v", e)
	}
	// The cheapest stuck listing is the one named.
	ls = append(same(3, 1.625), cl(0.7, 1.0, 0, 20*time.Hour), cl(0.6, 1.0, 0, 30*time.Hour))
	if e := pool(ls); e.Stuck != 4 || !ls[3].Stuck || !ls[4].Stuck {
		t.Errorf("cheapest stuck: %+v", e)
	}
}

func TestAgeText(t *testing.T) {
	for _, tc := range []struct {
		age  time.Duration
		want string
	}{
		{13 * time.Hour, "13 h"}, {26*time.Hour + 40*time.Minute, "26 h"}, {47 * time.Hour, "47 h"},
		{48 * time.Hour, "2 d"}, {3*24*time.Hour + 5*time.Hour, "3 d"},
	} {
		if got := ageText(tc.age); got != tc.want {
			t.Errorf("%v: %q, want %q", tc.age, got, tc.want)
		}
	}
}

func TestCautions(t *testing.T) {
	stuck := "A similar item has sat unsold for 26 h at 0.65 divine."
	for _, tc := range []struct {
		name string
		in   cautionFacts
		want []string
	}{
		{"none", cautionFacts{}, nil},
		{"one mod", cautionFacts{Unmatched: []string{"+1 to Level of all Minion Skills"}},
			[]string{`1 mod is not in the price: "+1 to Level of all Minion Skills".`}},
		// Joined by labelList.
		{"two mods", cautionFacts{Unmatched: []string{"A", "B"}},
			[]string{`2 mods are not in the price: "A" and "B".`}},
		{"four mods", cautionFacts{Unmatched: []string{"A", "B", "C", "D"}},
			[]string{`4 mods are not in the price: "A", "B", "C" and 1 more.`}},
		{"all, in order", cautionFacts{Stuck: stuck, Unmatched: []string{"A"}, Skipped: true, TimedOut: true},
			[]string{stuck, `1 mod is not in the price: "A".`,
				"Closer searches were skipped (rate limit). Try again in a minute.",
				"The trade search did not finish in time."}},
	} {
		got := tc.in.cautions()
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
		for _, c := range got {
			if !strings.HasSuffix(c, ".") {
				t.Errorf("%s: %q is no sentence", tc.name, c)
			}
		}
	}
}

// stuck is n listings like yours at 1.625 div and one lacking 1 unit at 40 %
// of that, listed 13 h ago.
func stuck(n int) []Listing { return append(same(n, 1.625), cl(0.65, 1.0, 0, 13*time.Hour)) }

// The tunables are a value: defaultParams is spec 8.5/8.6, and a variant
// changes the estimate without touching anything global.
func TestEstParams(t *testing.T) {
	d := defaultParams()
	want := estParams{QuantileThin: 0.20, QuantileMid: 0.30, QuantileDense: 0.40, QuantileSupportMid: 3, QuantileSupportDense: 6,
		SupportMid: 1.5, SupportDense: 6,
		EqualDeficit: 0.25, SlopeMin: 0.5, SlopeMax: 1.5, SlopeMinListings: 8, StuckAge: 12 * time.Hour,
		StuckFraction: 0.5, LikeDistance: 1.0, StuckLowersConfidence: true, SurplusWeight: 1}
	// Slope floor 0, correction bounded at 0.3, the fresh-outlier rule on.
	want.SlopeMin, want.MaxCorrection, want.FreshAge, want.FreshFactor = 0, 0.3, time.Hour, 0.5
	// Revision 5 (spec 9.5): a thin pool's slope is 0.25.
	want.SlopeThin = 0.25
	// The clearly better listing bounds the estimate (A2); A3 and A4 are measured and left out.
	want.BetterMargin = 1.5
	if d != want {
		t.Errorf("defaultParams() = %+v, want %+v", d, want)
	}
	// Ten listings like yours at 1..10 div: the 0.40 quantile is 4, a
	// variant's 0.30 is 3 (each corrected by 0.3 units at SlopeThin: their
	// units have no spread).
	var ls []Listing
	for i := range 10 {
		ls = append(ls, cl(float64(i+1), 0.3, 0, time.Hour)) // D 0.3: no cap
	}
	up := math.Pow(10, 0.3*SlopeThin)
	if e := estimatePoolWith(ls, "", poolNow, d); !approx(e.Value, 4*up) {
		t.Errorf("default: %v", e.Value)
	}
	v := d
	v.QuantileDense = 0.30
	if e := estimatePoolWith(ls, "", poolNow, v); !approx(e.Value, 3*up) {
		t.Errorf("dense quantile 0.30: %v", e.Value)
	}
	if e := pool(ls); !approx(e.Value, 4*up) {
		t.Errorf("default again: %v", e.Value)
	}
	// A wider "like yours" and an equal deficit that caps.
	v = d
	v.LikeDistance, v.EqualDeficit = 0.2, 0.3
	if e := estimatePoolWith(ls, "", poolNow, v); e.Like != 0 || !approx(e.Value, 1) {
		t.Errorf("like 0.2, equal 0.3: like %d value %v", e.Like, e.Value)
	}
	// A stuck listing lowers a medium confidence, never a high one (the
	// stuck caution is shown at every level).
	if e := estimatePoolWith(stuck(3), "", poolNow, d); e.Stuck != 3 || e.Confidence != ConfidenceLow || e.Reason != "a similar item is not selling" {
		t.Errorf("stuck at medium: %+v", e)
	}
	if e := estimatePoolWith(stuck(7), "", poolNow, d); e.Stuck != 7 || e.Confidence != ConfidenceHigh || e.Reason != "8 listings like yours" {
		t.Errorf("stuck at high: %+v", e)
	}
	// The stuck rule without lowering the confidence.
	v = d
	v.StuckLowersConfidence = false
	if e := estimatePoolWith(stuck(3), "", poolNow, v); e.Stuck != 3 || e.Confidence != ConfidenceMedium || e.Reason != "4 listings like yours" {
		t.Errorf("stuck without lowering: %+v", e)
	}
	v.StuckAge = 14 * time.Hour
	if e := estimatePoolWith(stuck(3), "", poolNow, v); e.Stuck != -1 {
		t.Errorf("stuck age 14 h: %+v", e)
	}
}

// Whether the pool prices only grows with its listings: one far listing (D 4.2, weight 2.2e-8)
// prices; thirty farther ones added (D 6) keep it pricing.
func TestPoolWeightFloorMonotone(t *testing.T) {
	ls := []Listing{cl(1, 4.2, 0, time.Hour)}
	if e := pool(ls); e.Value <= 0 {
		t.Fatalf("one listing at D 4.2: %+v", e)
	}
	for range 30 {
		ls = append(ls, cl(2, 6, 0, time.Hour))
	}
	if e := pool(ls); e.Value <= 0 {
		t.Errorf("with 30 farther listings: %+v", e)
	}
}

// withParams is pool with the default parameters changed by set.
func withParams(ls []Listing, set func(*estParams)) poolEstimate {
	p := defaultParams()
	set(&p)
	return estimatePoolWith(ls, "", poolNow, p)
}

// D1: a listing like yours at 0.026 div listed 6 min ago, the next at 0.091 (5.5 h, 4.1 h) and
// 0.152 (×4): with the fresh rule the cheapest is no cap and has no weight; the estimate leans
// on the 0.091 ones and says so. A listing without an index time is never skipped.
func TestPoolFreshOutlier(t *testing.T) {
	ls := []Listing{cl(0.026, 0, 0, 6*time.Minute), cl(0.091, 0, 0, 5*time.Hour+30*time.Minute), cl(0.091, 0, 0, 4*time.Hour+6*time.Minute)}
	for range 4 {
		ls = append(ls, cl(0.152, 0, 0, 3*time.Hour))
	}
	fresh := func(p *estParams) { p.FreshAge, p.FreshFactor = time.Hour, 0.5 }
	if e := withParams(slices.Clone(ls), func(p *estParams) { p.FreshAge = 0 }); !approx(e.Value, 0.026) || e.Fresh != 0 {
		t.Fatalf("without the rule: %+v", e)
	}
	e := withParams(ls, fresh)
	if !approx(e.Value, 0.091) || e.Fresh != 1 || e.FreshAge != 6*time.Minute || ls[0].Sets {
		t.Errorf("with the rule: %+v", e)
	}
	if d := freshDiagnostic(e.Fresh, e.FreshAge); d != "1 cheaper listing was listed 6 min ago and is likely to sell at once; it is not in the price." {
		t.Errorf("diagnostic %q", d)
	}
	if d := freshDiagnostic(2, 20*time.Minute); d != "2 cheaper listings were listed in the last hour and are likely to sell at once; they are not in the price." {
		t.Errorf("diagnostic %q", d)
	}
	// Two young ones, each below half the next: both skipped.
	two := append([]Listing{cl(0.005, 0, 0, 5*time.Minute), cl(0.02, 0, 0, 10*time.Minute)}, ls[1:]...)
	if e := withParams(two, fresh); !approx(e.Value, 0.091) || e.Fresh != 2 {
		t.Errorf("two young: %+v", e)
	}
	// Not far enough below the next one, the only candidate, or no index
	// time: not skipped.
	close := append([]Listing{cl(0.05, 0, 0, 6*time.Minute)}, ls[1:]...)
	alone := []Listing{cl(0.026, 0, 0, 6*time.Minute), cl(0.152, 2, 0, time.Hour)}
	unknown := slices.Clone(ls)
	unknown[0].Indexed = time.Time{}
	for name, c := range map[string][]Listing{"close": close, "alone": alone, "no index time": unknown} {
		if e := withParams(c, fresh); e.Fresh != 0 || !approx(e.Value, c[0].Divine) {
			t.Errorf("%s: %+v", name, e)
		}
	}
}

// An index time up to MaxClockSkew ahead of the local clock is age 0; one further ahead is like
// no index time (never fresh, never stuck).
func TestPoolFutureIndexTime(t *testing.T) {
	old := []Listing{cl(0.1, 0, 0, 5*time.Hour), cl(0.12, 0, 0, 6*time.Hour)}
	ahead := append([]Listing{cl(0.02, 0, 0, -2*time.Hour)}, old...)
	if e := pool(ahead); e.Fresh != 0 || !approx(e.Value, 0.02) {
		t.Errorf("2 h ahead: %+v", e)
	}
	skew := append([]Listing{cl(0.02, 0, 0, -3*time.Minute)}, old...)
	if e := pool(skew); e.Fresh != 1 || e.FreshAge != 0 || !approx(e.Value, 0.1) {
		t.Errorf("3 min ahead: %+v", e)
	}
	if MaxClockSkew != 5*time.Minute {
		t.Errorf("MaxClockSkew %v", MaxClockSkew)
	}
	for _, c := range []struct {
		ahead time.Duration
		age   time.Duration
		ok    bool
	}{{0, 0, true}, {-time.Hour, time.Hour, true}, {5 * time.Minute, 0, true}, {5*time.Minute + time.Second, 0, false}} {
		if age, ok := listingAge(poolNow.Add(c.ahead), poolNow); age != c.age || ok != c.ok {
			t.Errorf("%v ahead: age %v %v", c.ahead, age, ok)
		}
	}
	if _, ok := listingAge(time.Time{}, poolNow); ok {
		t.Error("no index time has an age")
	}
}

// D2: the correction b × (P − D) is bounded by MaxCorrection: one listing at D 4.2 reads 10^0.3
// × its price, not 10^4.2 ×.
func TestPoolMaxCorrection(t *testing.T) {
	ls := []Listing{cl(1, 4.2, 0, time.Hour)}
	if e := withParams(ls, func(p *estParams) { p.MaxCorrection = 0 }); !approx(e.Value, math.Pow(10, 4.2*SlopeThin)) {
		t.Fatalf("unbounded: %+v", e)
	}
	if e := withParams(ls, func(p *estParams) { p.MaxCorrection, p.SlopeThin = 0, 1 }); e.Value < 15000 {
		t.Fatalf("unbounded at slope 1 (the review's probe): %+v", e)
	}
	e := pool(ls)
	if MaxCorrection != 0.3 || !approx(e.Value, math.Pow(10, 0.3)) {
		t.Errorf("bounded: %+v", e)
	}
	if e := withParams([]Listing{cl(10, 0, 4, time.Hour)}, func(p *estParams) { p.MaxCorrection = 0.3 }); !approx(e.Value, 10/math.Pow(10, 0.3)) {
		t.Errorf("bounded down: %+v", e)
	}
}

// D3: the slope floor is a parameter; at 0 a pool where dearer items ask
// less fits slope 0, not 0.5.
func TestPoolSlopeFloor(t *testing.T) {
	var ls []Listing
	for i := range 8 {
		l := cl(float64(10-i), 0, 0, time.Hour)
		l.Item = rare(t1("stat_1", "+1 to X", float64(i+1)))
		for range i {
			l.Item.Mods = append(l.Item.Mods, t1(fmt.Sprintf("stat_%d", len(l.Item.Mods)+1), "+1 to Y", 1))
		}
		l.Cmp.Units = profileOf(l.Item, "").units() // as compareIn sets it
		ls = append(ls, l)
	}
	if e := pool(ls); SlopeMin != 0 || e.Slope != 0 {
		t.Errorf("floor 0: slope %v", e.Slope)
	}
	if e := withParams(ls, func(p *estParams) { p.SlopeMin = 0.5 }); e.Slope != 0.5 {
		t.Errorf("floor 0.5 (round 1): slope %v", e.Slope)
	}
}

// SurplusWeight scales the units of keys only the listing has (spec 8.3's
// +u′); a comparison keeps them apart (ListingOnly) so that the estimator
// can apply another weight than the shipped one.
func TestSurplusWeight(t *testing.T) {
	spirit := t1("stat_3981240776", "+40 to Spirit", 40)
	life := t1("stat_3299347043", "+50 to maximum Life", 50)
	life2 := t1("stat_3299347043", "+100 to maximum Life", 100)
	c := Compare(rare(life), rare(life2, spirit))
	if SurplusWeight != 1 || !approx(c.ListingOnly, 1) || !approx(c.Surplus, 1+SurplusWeight*1) || !approx(c.Units, 2) {
		t.Fatalf("comparison: P %v listing-only %v units %v", c.Surplus, c.ListingOnly, c.Units)
	}
	l := Listing{Divine: 4, Cmp: &c, Indexed: poolNow.Add(-time.Hour)}
	unbounded := func(p *estParams) { p.MaxCorrection = 0 }
	full := withParams([]Listing{l}, unbounded)
	half := withParams([]Listing{l}, func(p *estParams) { unbounded(p); p.SurplusWeight = 0.5 })
	if !approx(full.Value, 4/math.Pow(10, 2*SlopeThin)) || !approx(half.Value, 4/math.Pow(10, 1.5*SlopeThin)) {
		t.Errorf("weight 1: %v, weight 0.5: %v", full.Value, half.Value)
	}
}

// Estimator exposes the constants --json prints: the estimator's and the
// ratio rule's (craft advisor spec, revision 5).
func TestEstimatorExposesConstants(t *testing.T) {
	e := Estimator()
	if e.MaxCorrection != MaxCorrection || e.SlopeFloor != SlopeMin || e.SurplusWeight != SurplusWeight || e.FreshAge != FreshAge ||
		e.FreshFactor != FreshFactor || e.SlopeThin != SlopeThin || e.SlopePriorWeight != SlopePriorWeight || e.HypSlopeSpread != HypSlopeSpread ||
		e.HypSlopeMin != HypSlopeMin || e.HypSlopeMax != HypSlopeMax {
		t.Errorf("Estimator() = %+v", e)
	}
}

// A fitted slope that is not finite (an infinite listing price) is no fit: the typical slope,
// and the Revaluer's b is finite.
func TestSlopeNotFinite(t *testing.T) {
	u := []float64{0, 1, 2, 3, 4, 5, 6, 7}
	for _, p := range [][]float64{{1, 2, 3, 4, 5, 6, 7, math.Inf(1)}, {1, 2, 3, 4, 5, 6, 7, math.NaN()}} {
		if b, ok := fitSlope(u, p, defaultParams()); ok || b != SlopeThin {
			t.Errorf("prices %v: slope %v, fitted %v; want SlopeThin, no fit", p, b, ok)
		}
	}
}
