package price

import (
	"math"
	"strings"
)

// A single seller can list many near-identical items. Keep their distinct
// prices in the pool, but count their strongest comparison only once when
// deciding how independent the evidence is.
func adjustConfidence(e *poolEstimate, ps []pooled, ls []Listing, params estParams) {
	if e.Confidence == ConfidenceLow || e.Confidence == ConfidenceNone {
		return
	}
	best := map[string]float64{}
	var support float64
	for _, p := range ps {
		seller := strings.ToLower(ls[p.at].Seller)
		if seller == "" {
			support += p.s
			continue
		}
		if p.s > best[seller] {
			support += p.s - best[seller]
			best[seller] = p.s
		}
	}
	independent := supportConfidence(support, params)
	if reduced := capConfidence(e.Confidence, independent); reduced != e.Confidence {
		e.Confidence, e.Reason = reduced, "few independent sellers"
	}
	// The central half of the weighted prices ignores isolated extremes.
	if e.Q1 > 0 && e.Q3 > e.Q1*WideSpreadRatio*(1+unitEpsilon) && e.Support >= MinSpreadListings && e.Confidence != ConfidenceLow {
		// Reduce the effective evidence gradually for each doubling over
		// the tolerance. A deep pool can absorb some disagreement.
		penalty := 1 + math.Log2(e.Q3/e.Q1/WideSpreadRatio)
		if reduced := capConfidence(e.Confidence, supportConfidence(support/penalty, params)); reduced != e.Confidence {
			e.Confidence, e.Reason = reduced, "comparable prices vary widely"
		}
	}
}

// WideEquipmentRange uses the displayed estimate interval, including price
// caps. Even many sellers can't justify a precise quote if this spans more
// than the tolerance used for automatic listing prices.
func (r *Result) WideEquipmentRange() bool {
	if r == nil || r.Mine == nil || r.Mine.Rarity != "Rare" || r.HeadlineSource != SourceTrade || r.Basis != BasisSimilar || r.BoundKind != BoundNone || r.Revision != nil {
		return false
	}
	lo, ok := r.Rates.ToDivine(r.Low)
	hi, okHi := r.Rates.ToDivine(r.High)
	return ok && okHi && validPrice(lo) && validPrice(hi) && hi > lo*WideSpreadRatio*(1+unitEpsilon)
}

func (r *Result) checkRange() {
	if r.Confidence == ConfidenceHigh && r.WideEquipmentRange() {
		r.Confidence = ConfidenceMedium
		r.ConfidenceReason = "comparable prices vary widely"
	}
}
