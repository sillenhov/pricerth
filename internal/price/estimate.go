package price

import (
	"math"
	"slices"
	"sort"
	"strings"
)

// Pricing rules (spec "Pricing").
const (
	// OutlierWindow / OutlierDivisor: listings priced below 1/3 of the median
	// of the cheapest 20 are treated as bait and dropped.
	OutlierWindow  = 20
	OutlierDivisor = 3.0
	// MinBaitListings: below this many priced listings nothing is dropped as
	// bait (with 2 listings the cheaper one may well be the real price).
	MinBaitListings = 5
	// EstimateWindow / MinEstimateWindow: the estimate is the median of the
	// cheaper half of the listings left after outlier removal, at least
	// MinEstimateWindow (3) and at most EstimateWindow (10) of them (never
	// more than are kept): 20+ kept → 10, 10 kept → 5, 3–6 kept → 3. With few
	// listings the dearer half is mostly asks nobody pays (spec section 5).
	EstimateWindow    = 10
	MinEstimateWindow = 3
	// Confidence thresholds on the listings backing an estimate.
	HighConfidenceListings   = 8
	MediumConfidenceListings = 3
)

// Spread rule (spec "Model"): when the estimate window has at least
// MinSpreadListings listings and its upper quartile is more than
// WideSpreadRatio times its lower quartile, the estimate is shaky.
const (
	WideSpreadRatio   = 2.0
	MinSpreadListings = 4
)

// estimate is the result of the outlier rule and median.
type estimate struct {
	Value   float64 // median of the estimate window (see estimateWindow)
	Low     float64 // cheapest kept listing
	High    float64 // most expensive listing in the estimate window
	Used    int     // listings in the estimate window
	Kept    int     // listings after outlier removal
	Dropped int     // bait listings removed
	Wide    bool    // the window's prices vary widely (Q3 / Q1 > WideSpreadRatio)
}

// estimatePrices applies the outlier rule and returns the estimate of prices
// (all in one unit; no sellers). ok is false when there are no positive prices.
func estimatePrices(prices []float64) (estimate, bool) {
	ls := make([]pricedListing, len(prices))
	for i, p := range prices {
		ls[i].value = p
	}
	est, _, ok := estimateListings(ls)
	return est, ok
}

// estimateListings keeps each seller's cheapest listing (case-insensitive;
// listings without a seller are all kept), applies the outlier rule and takes
// the median. It returns the status of every listing, parallel to ls: used,
// above, bait, duplicate, or unpriced (value <= 0). ok is false when there are
// no positive values.
func estimateListings(ls []pricedListing) (est estimate, status []ListingStatus, ok bool) {
	return estimateListingsBy(ls, true)
}

// estimateListingsBy is estimateListings; with perSeller false a seller's
// further listings are kept like anyone's (no duplicate status).
func estimateListingsBy(ls []pricedListing, perSeller bool) (est estimate, status []ListingStatus, ok bool) {
	status = make([]ListingStatus, len(ls))
	cheapest := map[string]int{} // lower-cased seller → index of their cheapest listing
	var cands []int
	for i, l := range ls {
		if l.skip != "" {
			status[i] = l.skip
			continue
		}
		if l.value <= 0 {
			status[i] = ListingUnpriced
			continue
		}
		if seller := strings.ToLower(l.raw.Seller); seller != "" && perSeller {
			if j, seen := cheapest[seller]; seen {
				if l.value >= ls[j].value {
					status[i] = ListingDuplicate
					continue
				}
				status[j] = ListingDuplicate
			}
			cheapest[seller] = i
		}
		cands = append(cands, i)
	}
	// A seller's replaced listing is marked duplicate after being added.
	cands = slices.DeleteFunc(cands, func(i int) bool { return status[i] == ListingDuplicate })
	if len(cands) == 0 {
		return estimate{}, status, false
	}
	sort.SliceStable(cands, func(a, b int) bool { return ls[cands[a]].value < ls[cands[b]].value })
	kept := cands
	if len(cands) >= MinBaitListings {
		vals := make([]float64, min(OutlierWindow, len(cands)))
		for i := range vals {
			vals[i] = ls[cands[i]].value
		}
		cut := median(vals) / OutlierDivisor
		kept = nil
		for _, i := range cands {
			if ls[i].value >= cut {
				kept = append(kept, i)
			} else {
				status[i] = ListingBait
			}
		}
	}
	win := kept[:estimateWindow(len(kept))]
	wv := make([]float64, len(win))
	for k, i := range win {
		wv[k] = ls[i].value
		status[i] = ListingUsed
	}
	for _, i := range kept[len(win):] {
		status[i] = ListingAbove
	}
	est = estimate{
		Value:   median(wv),
		Low:     wv[0],
		High:    wv[len(wv)-1],
		Used:    len(win),
		Kept:    len(kept),
		Dropped: len(cands) - len(kept),
	}
	if q1 := quantile(wv, 0.25); len(wv) >= MinSpreadListings && q1 > 0 {
		est.Wide = quantile(wv, 0.75)/q1 > WideSpreadRatio
	}
	return est, status, true
}

// estimateWindow is how many of kept listings the estimate uses: the cheaper
// half (rounded up), at least MinEstimateWindow, at most EstimateWindow, never
// more than kept.
func estimateWindow(kept int) int {
	return min(kept, EstimateWindow, max(MinEstimateWindow, (kept+1)/2))
}

// quantile of an ascending slice by linear interpolation (h = (n−1)·p).
func quantile(sorted []float64, p float64) float64 {
	h := float64(len(sorted)-1) * p
	lo := int(math.Floor(h))
	if lo+1 >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	return sorted[lo] + (h-float64(lo))*(sorted[lo+1]-sorted[lo])
}

// median of an ascending slice.
func median(sorted []float64) float64 {
	n := len(sorted)
	switch {
	case n == 0:
		return 0
	case n%2 == 1:
		return sorted[n/2]
	default:
		return (sorted[n/2-1] + sorted[n/2]) / 2
	}
}

// confidenceFor maps the listings behind an estimate to a confidence.
func confidenceFor(listings int) Confidence {
	switch {
	case listings >= HighConfidenceListings:
		return ConfidenceHigh
	case listings >= MediumConfidenceListings:
		return ConfidenceMedium
	case listings > 0:
		return ConfidenceLow
	}
	return ConfidenceNone
}

// lowerConfidence drops c one level (high→medium, medium→low).
func lowerConfidence(c Confidence) Confidence {
	switch c {
	case ConfidenceHigh:
		return ConfidenceMedium
	case ConfidenceMedium:
		return ConfidenceLow
	}
	return c
}

// invert turns an estimate of "have per want" into "want per have" (Exalted
// Orb priced from the exalted→divine market).
func (e estimate) invert() estimate {
	if e.Value <= 0 || e.Low <= 0 || e.High <= 0 {
		return e
	}
	e.Value, e.Low, e.High = 1/e.Value, 1/e.High, 1/e.Low
	return e
}
