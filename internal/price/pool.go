package price

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"time"

	"pricerth/internal/numfmt"
)

// The estimate from compared listings (estimator spec 8.5, 8.6).
const (
	// QuantileThin, QuantileMid and QuantileDense are the quantile of the
	// adjusted asks taken as the estimate when the support is below
	// QuantileSupportMid, below QuantileSupportDense, and at or above it.
	QuantileThin         = 0.20
	QuantileMid          = 0.30
	QuantileDense        = 0.40
	QuantileSupportMid   = 3.0
	QuantileSupportDense = 6.0
	// SupportMid and SupportDense are the confidence thresholds: low below
	// SupportMid, medium below SupportDense, high from it.
	SupportMid   = 1.5
	SupportDense = 6.0
	// EqualDeficit: a listing lacking at most this many units is equal to
	// the user's item; the cheapest one caps the estimate.
	EqualDeficit = 0.25
	// SlopeMin and SlopeMax bound the log₁₀-price per unit fitted on the
	// pool; with fewer than SlopeMinListings listings, or no spread in their
	// units, it is SlopeThin, the median slope fitted on live pools (spec
	// 9.5; 1 until revision 5). A floor of 0 lets a market that does not pay
	// for the units say so (calibration-4).
	SlopeMin         = 0.0
	SlopeMax         = 1.5
	SlopeMinListings = 8
	SlopeThin        = 0.25
	// DPSSlope prices a non-unique weapon's DPS key, always: log₁₀ divine per unit of its term
	// DPSUnits × ln(theirs / mine), so 16 × 0.25 × ln 10 = the measured power 9.2 (spec 9.9).
	// Not fitted, shrunk or clamped.
	DPSSlope = 0.25
	// MaxCorrection bounds a listing's correction b × (P − D) to ± this, in
	// log₁₀ divine (a factor 2): a far listing's ask is no longer
	// multiplied by 10^(b × missing units) (calibration-4).
	MaxCorrection = 0.3
	// FreshAge and FreshFactor: the cheapest listing that caps the estimate
	// (lacking at most EqualDeficit units) listed less than FreshAge ago
	// below FreshFactor × the next one's price is about to sell: it caps
	// nothing and has no weight, while another such listing is left.
	FreshAge    = time.Hour
	FreshFactor = 0.5
	// StuckAge and StuckFraction: a comparable listing (deficit at most
	// CloseDeficit) listed at least StuckAge ago at no more than
	// StuckFraction of the estimate has not sold at that price. It lowers a
	// medium confidence to low (stuckReason), never a high one.
	StuckAge      = 12 * time.Hour
	StuckFraction = 0.5
	// SurplusWeight scales the units of a key only the listing has (the +u′
	// rule of spec 8.3) in its surplus.
	SurplusWeight = 1.0
	// BetterMargin: a listing that is not fresh (FreshAge), lacks at most CloseDeficit units and
	// is better by Surplus − Deficit ≥ BetterMargin bounds the estimate and High by its ask (the
	// cheapest such listing).
	BetterMargin = 1.5
	// stuckCapFactor: a listing unsold for StuckAge that lacks at most CloseDeficit units bounds
	// the estimate at stuckCapFactor × its adjusted ask. Measured and left out (spec 9.11): a
	// calibration variant only (estParams.StuckCapFactor), not in defaultParams; unexported.
	stuckCapFactor = 2.0

	// lowQuantile and highQuantile give the range.
	lowQuantile  = 0.10
	highQuantile = 0.60
	// usedWeight: without a listing like the user's item, Result.Listings
	// counts the ones with at least this weight.
	usedWeight = 0.05
	// minPoolWeight: a pool whose total weight is at most this has nothing like the user's item
	// and gives no estimate. Absolute, so that adding listings never stops a pool from pricing.
	minPoolWeight = 1e-9
	// basisNearest: the listings with the largest weight that decide "below"
	// and "above".
	basisNearest = 5
	// stuckReason is the confidence reason when a stuck listing lowered it.
	stuckReason = "a similar item is not selling"
)

// estParams are the estimator's tunables (spec 8.5, 8.6), a value so that a
// calibration run can try variants; defaultParams is the spec. The open-slot
// weight and the role lists are not here: they enter through the mod rules
// the summaries are built with.
type estParams struct {
	QuantileThin, QuantileMid, QuantileDense float64
	QuantileSupportMid, QuantileSupportDense float64 // the quantile's support thresholds
	SupportMid, SupportDense                 float64 // the confidence's support thresholds
	EqualDeficit                             float64
	SlopeMin, SlopeMax                       float64
	SlopeMinListings                         int
	SlopeThin                                float64 // the slope of a pool too thin to fit one
	StuckAge                                 time.Duration
	StuckFraction                            float64
	LikeDistance                             float64
	// StuckLowersConfidence: a stuck listing lowers a medium confidence to
	// low (high stays high).
	StuckLowersConfidence bool
	// MaxCorrection bounds a listing's correction b × (P − D), in log₁₀
	// divine; 0 = unbounded.
	MaxCorrection float64
	// FreshAge and FreshFactor: the cheapest cap candidate listed less than
	// FreshAge ago below FreshFactor × the next one's price is about to
	// sell; it is no cap and has no weight. FreshAge 0 = off.
	FreshAge    time.Duration
	FreshFactor float64
	// SurplusWeight scales the listing-only units of a comparison
	// (Comparison.ListingOnly) instead of the shipped SurplusWeight.
	SurplusWeight float64
	// BetterMargin (A2), StuckCapFactor (A3; variant, off): 0 = off. AdaptiveBandwidth (A4): the
	// estimate's weights are exp(−((D+P)/h)²), h = max(1, the smallest D + P); the support keeps
	// h = 1. Only A2 is in defaultParams (A5, spec 9.11).
	BetterMargin      float64
	StuckCapFactor    float64
	AdaptiveBandwidth bool
	// InterpolatedQuantile (optional, see spec 9.12): the estimate, Low and High interpolate
	// between the two listings around the quantile (interpolatedQuantile) instead of taking the
	// one listing whose cumulative weight reaches it (weightedQuantile).
	InterpolatedQuantile bool
}

// defaultParams are the tunables of spec 8.5 and 8.6.
func defaultParams() estParams {
	return estParams{
		QuantileThin: QuantileThin, QuantileMid: QuantileMid, QuantileDense: QuantileDense,
		QuantileSupportMid: QuantileSupportMid, QuantileSupportDense: QuantileSupportDense,
		SupportMid: SupportMid, SupportDense: SupportDense,
		EqualDeficit: EqualDeficit,
		SlopeMin:     SlopeMin, SlopeMax: SlopeMax, SlopeMinListings: SlopeMinListings, SlopeThin: SlopeThin,
		StuckAge: StuckAge, StuckFraction: StuckFraction,
		LikeDistance:          LikeDistance,
		StuckLowersConfidence: true,
		MaxCorrection:         MaxCorrection,
		FreshAge:              FreshAge, FreshFactor: FreshFactor,
		SurplusWeight: SurplusWeight,
		// A2 kept; A3 (stuckCapFactor) and A4 (AdaptiveBandwidth) left out, each worse on a
		// calibration set (spec 9.11); they stay as calibration variants.
		BetterMargin: BetterMargin,
		// Variant, off: see spec 9.12 (a listing of negligible weight anchors it).
	}
}

// poolEstimate is the estimate from a pool of compared listings. Prices are
// in divine.
type poolEstimate struct {
	Value, Low, High float64
	// Quartiles of stat-adjusted asking prices, before price caps.
	Q1, Q3             float64
	OriginalConfidence Confidence
	Support            float64 // Σ weights
	Slope              float64 // log₁₀ divine per value unit
	Like               int     // listings with D + P ≤ LikeDistance
	Used               int     // Result.Listings: Like, else the listings with weight ≥ usedWeight (≥ 1)
	Basis              Basis
	Confidence         Confidence // medium is lowered to low when a listing is stuck
	Reason             string
	// Sets is the index of the listing the estimate leans on: the one at
	// the quantile (8.5's step rule; the lower neighbour with the
	// interpolated variant), or the one that caps it (the cheapest equal
	// listing, or the clearly better one of A2); −1 if none.
	Sets  int
	Stuck int // index of the cheapest stuck listing; −1 if none
	// Better is the index of the clearly better listing whose ask bounds the estimate (A2),
	// StuckCap of the long-unsold listing that does (A3); −1 when none binds.
	Better, StuckCap int
	// Fresh counts the listings left out as about to sell (FreshAge);
	// FreshAge is the age of the last of them.
	Fresh    int
	FreshAge time.Duration
	// N is how many listings the estimate compared (those the slope fit
	// sees); Fitted says whether Slope was fitted on them (false: SlopeThin,
	// too few listings or no spread in units).
	N      int
	Fitted bool
}

// pooled is one listing of the estimate.
type pooled struct {
	at      int     // index in the listings
	price   float64 // divine
	d, p, w float64
	s       float64 // its weight in the support: exp(−(D+P)²) (w is the estimate's, A4)
	dps     float64 // the fixed-slope DPS term in P − D (Comparison.DPSTerm); 0 without
	a       float64 // adjusted ask, log₁₀ divine
	fresh   bool    // about to sell: no cap, no weight
}

// estimatePoolWith estimates the user's item's price from listings of an item
// of class at time now with the tunables p (spec 8.5): the listings with a
// comparison, a price in divine and not incomparable count; the others are
// left out. It sets Sets on the listing the estimate leans on and Stuck on
// every stuck listing. Each listing's Cmp must be compareIn(class, …)'s: its
// Units are the listing's value units for class.
//
// Two slopes on a non-unique weapon's pool: the DPS key's term (Comparison.DPSTerm) is priced at
// DPSSlope, the other units at the slope fitted on the asks net of it (a listing without DPS is
// left out of that fit); a listing's correction is DPSSlope × term + clamp(b × (P − D − term),
// ±MaxCorrection). Without such a term (every other pool) it is b × (P − D), clamped, as before.
func estimatePoolWith(listings []Listing, class string, now time.Time, p estParams) poolEstimate {
	e := poolEstimate{Sets: -1, Stuck: -1, Better: -1, StuckCap: -1}
	var ps []pooled
	var units, asks []float64
	for i, l := range listings {
		if !inPool(l) {
			continue
		}
		c := l.Cmp
		surplus := c.Surplus + (p.SurplusWeight-SurplusWeight)*c.ListingOnly
		// A tablet's uses first: its ask as at the user's uses.
		pl := pooled{at: i, price: l.Divine * math.Pow(10, c.UsesTerm), d: c.Deficit, p: surplus, w: math.Exp(-math.Pow(c.Deficit+surplus, 2))}
		pl.s = pl.w
		if c.FixedDPS {
			pl.dps = c.DPSTerm
		}
		ps = append(ps, pl)
	}
	if len(ps) == 0 {
		return e
	}
	e.Fresh, e.FreshAge = markFresh(ps, listings, now, p)
	// An ignored undercut must not affect the fitted slope, basis, or seller
	// count either. Zero quantile weight alone would still let it do so.
	ps = slices.DeleteFunc(ps, func(l pooled) bool {
		listings[l.at].fresh = l.fresh
		return l.fresh
	})
	e.N = len(ps)
	for _, l := range ps {
		c := listings[l.at].Cmp
		if c.FixedDPS && c.NoDPS {
			continue
		}
		units = append(units, c.Units)
		asks = append(asks, math.Log10(l.price)-DPSSlope*l.dps)
	}
	// Without weight (every listing far from the user's item) the pool says
	// nothing: no estimate. The support's weights (h = 1) decide.
	total := 0.0
	for _, l := range ps {
		total += l.s
	}
	if total <= minPoolWeight {
		e.Support = total
		return e
	}
	if p.AdaptiveBandwidth {
		adaptBandwidth(ps)
	}
	e.Slope, e.Fitted = fitSlopeLog(units, asks, p)
	as, ws := make([]float64, len(ps)), make([]float64, len(ps))
	for i := range ps {
		corr := e.Slope * (ps[i].p - ps[i].d - ps[i].dps)
		if p.MaxCorrection > 0 {
			corr = max(-p.MaxCorrection, min(p.MaxCorrection, corr))
		}
		corr += DPSSlope * ps[i].dps
		ps[i].a = math.Log10(ps[i].price) - corr
		as[i], ws[i] = ps[i].a, ps[i].w
		e.Support += ps[i].s
		if ps[i].d+ps[i].p <= p.LikeDistance+unitEpsilon && !ps[i].fresh {
			e.Like++
		}
	}
	// priceAt is listing i's adjusted ask in divine: its own price when the
	// adjustment is nil (no rounding through the logarithm).
	priceAt := func(i int) float64 {
		if ps[i].p == ps[i].d && ps[i].dps == 0 {
			return ps[i].price
		}
		return math.Pow(10, as[i])
	}
	// quantileAt is the weighted q-quantile in divine and the index in ps of
	// the listing it leans on.
	quantileAt := func(q float64) (float64, int) {
		if !p.InterpolatedQuantile {
			i := weightedQuantile(as, ws, q)
			return priceAt(i), i
		}
		lo, hi, frac := interpolatedQuantile(as, ws, q)
		if frac == 0 || as[lo] == as[hi] { // no rounding through the logarithm
			return priceAt(lo), lo
		}
		return math.Pow(10, as[lo]+frac*(as[hi]-as[lo])), lo
	}
	var q int
	e.Value, q = quantileAt(quantileFor(e.Support, p))
	e.Sets = ps[q].at
	if eq := cheapestEqual(ps, p.EqualDeficit); eq >= 0 && ps[eq].price < e.Value {
		e.Value, e.Sets = ps[eq].price, ps[eq].at
	}
	// A clearly better listing (A2) and a long-unsold close one (A3) bound
	// the estimate; the lower bound binds when it is below it.
	better, stuck := -1, -1
	if p.BetterMargin > 0 {
		better = cheapestBetter(ps, listings, now, p)
	}
	stuckCap := math.Inf(1)
	if p.StuckCapFactor > 0 {
		for i, c := range ps {
			age, ok := listingAge(listings[c.at].Indexed, now)
			if ok && age >= p.StuckAge && c.d <= CloseDeficit+unitEpsilon && p.StuckCapFactor*priceAt(i) < stuckCap {
				stuck, stuckCap = i, p.StuckCapFactor*priceAt(i)
			}
		}
	}
	switch {
	case better >= 0 && ps[better].price < e.Value && ps[better].price <= stuckCap:
		e.Value, e.Sets, e.Better = ps[better].price, ps[better].at, ps[better].at
	case stuck >= 0 && stuckCap < e.Value:
		e.Value, e.Sets, e.StuckCap = stuckCap, ps[stuck].at, ps[stuck].at
	}
	e.Q1, _ = quantileAt(.25)
	e.Q3, _ = quantileAt(.75)
	low, _ := quantileAt(lowQuantile)
	high, _ := quantileAt(highQuantile)
	e.Low, e.High = math.Min(low, e.Value), math.Max(high, e.Value)
	if better >= 0 {
		e.High = math.Max(math.Min(e.High, ps[better].price), e.Value) // A2 bounds High too
	}
	listings[e.Sets].Sets = true
	e.Used = e.Like
	if e.Used == 0 {
		for _, l := range ps {
			if l.w >= usedWeight {
				e.Used++
			}
		}
		e.Used = max(e.Used, 1)
	}
	e.Basis = poolBasis(ps, e.Like)
	e.Confidence = supportConfidence(e.Support, p)
	if e.Better >= 0 || e.StuckCap >= 0 {
		e.Basis = BasisBelow // worth less than that listing's ask (A2, A3)
	}
	if e.Better >= 0 {
		e.Confidence = capConfidence(e.Confidence, ConfidenceLow)
	}
	for _, c := range ps {
		l := &listings[c.at]
		if age, ok := listingAge(l.Indexed, now); ok && c.d <= CloseDeficit+unitEpsilon && age >= p.StuckAge && c.price <= p.StuckFraction*e.Value {
			l.Stuck = true
			if e.Stuck < 0 || c.price < listings[e.Stuck].Divine {
				e.Stuck = c.at
			}
		}
	}
	e.Reason = confidenceReason(e.Confidence, e.Like, e.Used)
	if e.Stuck >= 0 && p.StuckLowersConfidence && e.Confidence == ConfidenceMedium {
		e.Confidence, e.Reason = ConfidenceLow, stuckReason
	}
	e.OriginalConfidence = e.Confidence
	adjustConfidence(&e, ps, listings, p)
	return e
}

// PoolFit recomputes support and slope from res.Compared at the time of the check.
// It returns zeros without comparable listings and leaves res unchanged.
func PoolFit(res *Result) (support, slope float64) {
	if res == nil || !slices.ContainsFunc(res.Compared, inPool) {
		return 0, 0
	}
	class := ""
	if res.Item != nil {
		class = res.Item.Class
	}
	at := res.EstimatedAt
	if at.IsZero() {
		at = time.Now()
	}
	e := estimatePoolWith(slices.Clone(res.Compared), class, at, defaultParams())
	return e.Support, e.Slope
}

// EstimatorParams are the estimator's tuned constants as the calibration
// reads them (spec 8.5): the bound on a listing's correction, the floor of
// the fitted slope, the weight of the units only a listing has, the
// fresh-outlier rule's age and factor, and the slope of a pool too thin to
// fit one; and the ratio rule's (craft advisor spec, revision 5; spec
// 9.6): the weight of SlopeThin against a fitted slope, the spread of the
// range and the bounds of the slope.
type EstimatorParams struct {
	MaxCorrection, SlopeFloor, SurplusWeight float64
	FreshAge                                 time.Duration
	FreshFactor                              float64
	SlopeThin                                float64
	SlopePriorWeight, HypSlopeSpread         float64
	HypSlopeMin, HypSlopeMax                 float64
}

// Estimator is the estimator's constants in use.
func Estimator() EstimatorParams {
	p := defaultParams()
	return EstimatorParams{MaxCorrection: p.MaxCorrection, SlopeFloor: p.SlopeMin, SurplusWeight: p.SurplusWeight,
		FreshAge: p.FreshAge, FreshFactor: p.FreshFactor, SlopeThin: p.SlopeThin,
		SlopePriorWeight: SlopePriorWeight, HypSlopeSpread: HypSlopeSpread, HypSlopeMin: HypSlopeMin, HypSlopeMax: HypSlopeMax}
}

// inPool reports whether l counts in the estimate: compared, not
// incomparable, priced in divine.
func inPool(l Listing) bool {
	return l.Cmp != nil && !l.Cmp.Incomparable && l.Divine > 0 &&
		l.Status != ListingUnpriced && l.Status != ListingIncomparable
}

// cheapestEqual is the index in ps of the cheapest listing lacking at most
// equal units; −1 if none.
func cheapestEqual(ps []pooled, equal float64) int {
	at := -1
	for i, p := range ps {
		if p.d <= equal+unitEpsilon && !p.fresh && (at < 0 || p.price < ps[at].price) {
			at = i
		}
	}
	return at
}

// markFresh marks the cap candidates (lacking at most EqualDeficit units)
// that are about to sell: cheapest first, while the cheapest was listed less
// than FreshAge ago, another candidate is left and its price is below
// FreshFactor × the next one's. A listing without an age (listingAge) is
// never marked. Marked listings get weight 0. It returns how many it marked and
// the age of the last.
func markFresh(ps []pooled, listings []Listing, now time.Time, p estParams) (n int, age time.Duration) {
	if p.FreshAge <= 0 {
		return 0, 0
	}
	var cands []int
	for i := range ps {
		if ps[i].d <= p.EqualDeficit+unitEpsilon {
			cands = append(cands, i)
		}
	}
	slices.SortStableFunc(cands, func(a, b int) int { return cmp.Compare(ps[a].price, ps[b].price) })
	for len(cands) >= 2 {
		c, next := &ps[cands[0]], ps[cands[1]]
		a, ok := listingAge(listings[c.at].Indexed, now)
		if !ok || a >= p.FreshAge || c.price >= p.FreshFactor*next.price {
			break
		}
		c.fresh, c.w, c.s = true, 0, 0
		n, age = n+1, a
		cands = cands[1:]
	}
	return n, age
}

// adaptBandwidth sets the estimate's weights of ps to exp(−((D+P)/h)²) with h = max(1, the
// smallest D + P of a listing that is not fresh): when no listing is within one unit, the
// nearest ones share the weight instead of the nearest taking it all. Fresh listings keep weight
// 0; the support's weights (pooled.s) are not changed.
func adaptBandwidth(ps []pooled) {
	h := math.Inf(1)
	for _, c := range ps {
		if !c.fresh {
			h = math.Min(h, c.d+c.p)
		}
	}
	if math.IsInf(h, 1) || h <= 1 {
		return
	}
	for i := range ps {
		if !ps[i].fresh {
			ps[i].w = math.Exp(-math.Pow((ps[i].d+ps[i].p)/h, 2))
		}
	}
}

// cheapestBetter is the index in ps of the cheapest listing that is clearly better than the
// user's item: not fresh (listed at least FreshAge ago, or of unknown age, as the fresh rule
// reads it), lacking at most CloseDeficit units and better by Surplus − Deficit ≥ BetterMargin;
// −1 if none.
func cheapestBetter(ps []pooled, listings []Listing, now time.Time, p estParams) int {
	at := -1
	for i, c := range ps {
		if c.fresh || c.d > CloseDeficit+unitEpsilon || c.p-c.d < p.BetterMargin-unitEpsilon {
			continue
		}
		if age, ok := listingAge(listings[c.at].Indexed, now); ok && p.FreshAge > 0 && age < p.FreshAge {
			continue
		}
		if at < 0 || c.price < ps[at].price {
			at = i
		}
	}
	return at
}

// MaxClockSkew is how far ahead of the local clock a listing's index time
// may be and still count (as age 0): clocks differ.
const MaxClockSkew = 5 * time.Minute

// listingAge is how long ago a listing indexed at at was, at now: an index time up to
// MaxClockSkew ahead is age 0; none, or one further ahead, has no age (false): such a listing is
// never fresh and never stuck.
func listingAge(at, now time.Time) (time.Duration, bool) {
	if at.IsZero() {
		return 0, false
	}
	age := now.Sub(at)
	if age < -MaxClockSkew {
		return 0, false
	}
	return max(age, 0), true
}

// freshDiagnostic is the diagnostic line for n listings left out as about
// to sell, the last listed age ago.
func freshDiagnostic(n int, age time.Duration) string {
	if n == 1 {
		return fmt.Sprintf("1 cheaper listing was listed %d min ago and is likely to sell at once; it is not in the price.", max(1, int(age.Minutes())))
	}
	return fmt.Sprintf("%d cheaper listings were listed in the last hour and are likely to sell at once; they are not in the price.", n)
}

// poolBasis is "similar" when a listing is like the user's item; else, over
// the basisNearest listings with the largest weight, "below" when all are
// better, "above" when all are worse, "similar" otherwise.
func poolBasis(ps []pooled, like int) Basis {
	if like > 0 {
		return BasisSimilar
	}
	near := slices.Clone(ps)
	slices.SortStableFunc(near, func(a, b pooled) int {
		switch {
		case a.w > b.w:
			return -1
		case a.w < b.w:
			return 1
		}
		return 0
	})
	near = near[:min(len(near), basisNearest)]
	if !slices.ContainsFunc(near, func(p pooled) bool { return p.p <= p.d }) {
		return BasisBelow
	}
	if !slices.ContainsFunc(near, func(p pooled) bool { return p.d <= p.p }) {
		return BasisAbove
	}
	return BasisSimilar
}

// quantileFor is the quantile of the adjusted asks taken as the estimate at
// support s.
func quantileFor(s float64, p estParams) float64 {
	switch {
	case s >= p.QuantileSupportDense:
		return p.QuantileDense
	case s >= p.QuantileSupportMid:
		return p.QuantileMid
	}
	return p.QuantileThin
}

// supportConfidence is the confidence at support s.
func supportConfidence(s float64, p estParams) Confidence {
	switch {
	case s >= p.SupportDense:
		return ConfidenceHigh
	case s >= p.SupportMid:
		return ConfidenceMedium
	}
	return ConfidenceLow
}

// confidenceReason says why the confidence is c with like listings like the
// user's item and listings behind the estimate (spec 8.6): "{like} listings
// like yours" at medium or high, "{listings} similar listings" there without
// one like yours; at low "few listings like yours", or "no listing close to
// yours" without one.
func confidenceReason(c Confidence, like, listings int) string {
	switch {
	case c == ConfidenceLow && like == 0:
		return "no listing close to yours"
	case c == ConfidenceLow:
		return "few listings like yours"
	case like == 0 && listings == 1:
		return "1 similar listing"
	case like == 0:
		return fmt.Sprintf("%d similar listings", listings)
	case like == 1:
		return "1 listing like yours"
	}
	return fmt.Sprintf("%d listings like yours", like)
}

// interpolatedQuantile is the weighted q-quantile of vs between two listings (optional, see spec
// 9.12): sorted by value, listing i sits at the middle of its weight, p_i = (C_{i−1} + w_i/2) /
// W (C the weight before it). The quantile is vs[lo] + frac × (vs[hi] − vs[lo]): the first
// listing for q ≤ p_1, the last for q ≥ p_n, else the two neighbours of q by position. lo is the
// lower neighbour, the listing itself when q falls on its position (frac 0). A listing without
// weight (a fresh outlier set aside) has no position. At least one weight must be positive.
func interpolatedQuantile(vs, ws []float64, q float64) (lo, hi int, frac float64) {
	order := make([]int, 0, len(vs))
	total := 0.0
	for i := range vs {
		if ws[i] > 0 {
			order = append(order, i)
			total += ws[i]
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case vs[a] < vs[b]:
			return -1
		case vs[a] > vs[b]:
			return 1
		}
		return 0
	})
	pos := make([]float64, len(order))
	run := 0.0
	for k, i := range order {
		pos[k] = (run + ws[i]/2) / total
		run += ws[i]
	}
	const eps = 1e-12
	switch last := len(order) - 1; {
	case q <= pos[0]+eps:
		return order[0], order[0], 0
	case q >= pos[last]-eps:
		return order[last], order[last], 0
	}
	k := 0
	for k+1 < len(order) && pos[k+1] <= q+eps {
		k++
	}
	if math.Abs(q-pos[k]) <= eps || pos[k+1] <= pos[k] {
		return order[k], order[k], 0
	}
	return order[k], order[k+1], (q - pos[k]) / (pos[k+1] - pos[k])
}

// weightedQuantile is the index in vs of the weighted q-quantile: sorted by
// value, the first at which the running weight reaches q × Σ ws. vs must not
// be empty.
func weightedQuantile(vs, ws []float64, q float64) int {
	order := make([]int, len(vs))
	total := 0.0
	for i := range order {
		order[i] = i
		total += ws[i]
	}
	slices.SortStableFunc(order, func(a, b int) int {
		switch {
		case vs[a] < vs[b]:
			return -1
		case vs[a] > vs[b]:
			return 1
		}
		return 0
	})
	run := 0.0
	for _, i := range order {
		run += ws[i]
		if run >= q*total*(1-1e-12) {
			return i
		}
	}
	return order[len(order)-1]
}

// fitSlope is the least-squares slope of log₁₀ price on units, clamped to
// [p.SlopeMin, p.SlopeMax], and true; p.SlopeThin and false with fewer than
// p.SlopeMinListings listings or no spread in units (spec 9.5).
func fitSlope(units, prices []float64, p estParams) (float64, bool) {
	ys := make([]float64, len(prices))
	for i, pr := range prices {
		ys[i] = math.Log10(pr)
	}
	return fitSlopeLog(units, ys, p)
}

// fitSlopeLog is fitSlope of the asks ys in log₁₀ divine (on a weapon's pool
// net of the DPS term: estimatePoolWith).
func fitSlopeLog(units, ys []float64, p estParams) (float64, bool) {
	n := len(units)
	if n < p.SlopeMinListings {
		return p.SlopeThin, false
	}
	var mx, my float64
	for i := range n {
		mx += units[i]
		my += ys[i]
	}
	mx, my = mx/float64(n), my/float64(n)
	var sxx, sxy float64
	for i := range n {
		sxx += (units[i] - mx) * (units[i] - mx)
		sxy += (units[i] - mx) * (ys[i] - my)
	}
	slope := sxy / sxx
	if sxx < 1e-9 || math.IsNaN(slope) || math.IsInf(slope, 0) {
		// No spread, or a price that is not finite.
		return p.SlopeThin, false
	}
	return min(p.SlopeMax, max(p.SlopeMin, slope)), true
}

// Cautions (spec 8.6): facts that can make the price wrong, as sentences.
const (
	skippedCaution = "Closer searches were skipped (rate limit). Try again in a minute."
	timeoutCaution = "The trade search did not finish in time."
	// noModDataCaution replaces the unmatched-mods caution when the stat
	// data could not be loaded.
	noModDataCaution = "Mod data could not be loaded: no mod is in the price."
)

// cautionFacts are the facts behind a result's cautions. What kind of number the headline is
// when it is not the item's own price (a floor or a ceiling) is not a caution: it is
// Result.BoundReason.
type cautionFacts struct {
	Stale     string   // the headline's aggregator served an expired copy (staleCopyCaution); "" = none
	Better    string   // the clearly-better-listing caution (betterCaution); "" = none
	Stuck     string   // the stuck-listing caution (stuckCaution); "" = none
	Unmatched []string // texts of the user's mods that are not in the price
	NoModData bool     // the stat data could not be loaded: no mod is in the price
	Skipped   bool     // a closer search was skipped for the rate limit
	TimedOut  bool     // the trade search did not finish in time
}

// cautions returns the cautions in their order of importance.
func (f cautionFacts) cautions() []string {
	var out []string
	if f.Stale != "" {
		out = append(out, f.Stale)
	}
	if f.Better != "" {
		out = append(out, f.Better)
	}
	if f.Stuck != "" {
		out = append(out, f.Stuck)
	}
	if f.NoModData {
		out = append(out, noModDataCaution)
	} else if n := len(f.Unmatched); n > 0 {
		// Joined like every other list: at most maxLabels named, "and" before the last
		// (labelList).
		quoted := make([]string, 0, n)
		for _, t := range f.Unmatched {
			quoted = append(quoted, `"`+t+`"`)
		}
		texts := labelList(quoted)
		if n == 1 {
			out = append(out, fmt.Sprintf("1 mod is not in the price: %s.", texts))
		} else {
			out = append(out, fmt.Sprintf("%d mods are not in the price: %s.", n, texts))
		}
	}
	if f.Skipped {
		out = append(out, skippedCaution)
	}
	if f.TimedOut {
		out = append(out, timeoutCaution)
	}
	return out
}

// stuckCaution is the caution for a stuck listing indexed at the given time
// and priced at price (in the headline's unit).
func stuckCaution(indexed, now time.Time, price Amount) string {
	return fmt.Sprintf("A similar item has sat unsold for %s at %s.", ageText(now.Sub(indexed)), cautionAmount(price))
}

// betterCautionOf is the A2 caution of listing l, amount converting divine to the headline's
// unit. The bound is l's ask as at the user's uses (a tablet's): with the same uses that is its
// ask; with others the caution names them and l's own ask.
func betterCautionOf(l Listing, amount func(float64) Amount) string {
	if l.Cmp != nil && l.Cmp.UsesTerm != 0 && l.Item != nil && l.Item.Uses > 0 {
		uses := fmt.Sprintf("%d uses", l.Item.Uses)
		if l.Item.Uses == 1 {
			uses = "1 use"
		}
		return fmt.Sprintf("A clearly better item with %s is listed at %s.", uses, cautionAmount(amount(l.Divine)))
	}
	return betterCaution(amount(l.Divine))
}

// betterCaution is the caution when a clearly better listing at price bounds the estimate.
func betterCaution(price Amount) string {
	return fmt.Sprintf("A clearly better item is listed at %s.", cautionAmount(price))
}

// cautionAmount is a price inside a caution (or a confidence reason): two significant digits,
// trailing zeros dropped, and the unit's word, as the overlay prints an estimate ("3 divine",
// "64 exalted", "0.32 divine"). Amount.String() keeps its own form for the dry run.
func cautionAmount(a Amount) string {
	return numfmt.Num(a.Value, numfmt.SigEstimate) + " " + string(a.Unit)
}

// ageText is an age in whole hours below two days ("26 h"), else in whole
// days ("3 d").
func ageText(age time.Duration) string {
	if h := int(age.Hours()); h < 48 {
		return fmt.Sprintf("%d h", h)
	}
	return fmt.Sprintf("%d d", int(age.Hours()/24))
}
