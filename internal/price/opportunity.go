package price

import (
	"context"
	"pricerth/internal/parser"
	"strings"
)

// CandidateSummary uses the same item roles and trade matcher as the check.
func CandidateSummary(it *parser.Item, deps Deps) *ItemSummary {
	return mineSummaryWith(it, deps.Stats, deps.Mods)
}

type Benchmark struct {
	Low, Fair, High float64
	Sellers, Near   int
	Confidence      Confidence
	Supported       bool
	Reason          string
}

// BenchmarkOffer removes this candidate and its seller before comparing
// it with independent sellers in the already-fetched pool.
func (r *Result) BenchmarkOffer(ctx context.Context, candidate Listing) (Benchmark, error) {
	no := func(reason string) (Benchmark, error) { return Benchmark{Reason: reason}, nil }
	if r == nil || r.Item == nil || candidate.Item == nil || r.IsOwn(candidate) {
		return no("No independent comparison for this item.")
	}
	mine := *candidate.Item
	if mine.Rarity != "Rare" && mine.Rarity != "Magic" {
		return no("Price comparisons require rare or magic equipment.")
	}
	if r.Mine != nil {
		mine.weights = r.Mine.weights
		mine.OpenSlotValue = r.Mine.OpenSlotValue
	}
	seen := map[string]bool{}
	var ls []Listing
	near := 0
	for _, l := range r.MarketListings() {
		if err := ctx.Err(); err != nil {
			return Benchmark{}, err
		}
		if l.Seller == "" || l.Item == nil || l.Item == candidate.Item || !validPrice(l.Divine) || l.fresh || l.Stuck || r.IsOwn(l) || l.Status == ListingDuplicate || l.Status == ListingBait || l.Status == ListingUnpriced || l.Status == ListingNotCompared {
			continue
		}
		if l.ID != "" && l.ID == candidate.ID || strings.EqualFold(l.Seller, candidate.Seller) || r.OwnListing != nil && strings.EqualFold(l.Seller, r.OwnListing.Seller) {
			continue
		}
		if l.Item.Rarity != mine.Rarity || l.Item.Corrupted != mine.Corrupted || !strings.EqualFold(l.Item.BaseType, mine.BaseType) {
			continue
		}
		if candidate.Seller == "" && exactRareCopy(&mine, l.Item) {
			continue
		}
		seller := strings.ToLower(l.Seller)
		if seen[seller] {
			continue
		}
		c := compareIn(r.Item.Class, &mine, l.Item)
		if c.Incomparable {
			continue
		}
		seen[seller] = true
		l.Cmp, l.Sets = &c, false
		ls = append(ls, l)
		if c.Deficit+c.Surplus <= LikeDistance+unitEpsilon {
			near++
		}
	}
	b := Benchmark{Sellers: len(ls), Near: near}
	if near < 3 {
		b.Reason = "Fewer than three close independent sellers."
		return b, nil
	}
	e := estimatePoolWith(ls, r.Item.Class, r.EstimatedAt, defaultParams())
	b.Confidence = e.Confidence
	if e.Basis != BasisSimilar || e.Like < 3 || e.Confidence != ConfidenceHigh && e.Confidence != ConfidenceMedium || !validPrice(e.Low) || e.Low > e.Value || e.High < e.Value || e.High > e.Low*WideSpreadRatio {
		b.Reason = "Evidence is too weak or the asking range too wide."
		return b, nil
	}
	b.Low, b.Fair, b.High, b.Supported = e.Low, e.Value, e.High, true
	return b, nil
}
