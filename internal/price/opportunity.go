package price

import (
	"context"
	"slices"
	"strings"

	"pricerth/internal/parser"
)

// CandidateSummary uses the same item roles and trade matcher as the check.
func CandidateSummary(it *parser.Item, deps Deps) *ItemSummary {
	s := mineSummaryWith(it, deps.Stats, deps.Mods)
	if it != nil && it.Rarity == parser.RarityMagic {
		s.BaseType = it.MagicBaseType()
	}
	return s
}

type Benchmark struct {
	Peers           []Listing
	WithoutAnchor   float64
	Low, Fair, High float64
	Sellers, Near   int
	Confidence      Confidence
	Supported       bool
	Reason          string
}

// BenchmarkOffer removes this candidate and its seller before comparing
// it with independent sellers in the already-fetched pool.
func (r *Result) BenchmarkOffer(ctx context.Context, candidate Listing) (Benchmark, error) {
	return r.benchmark(ctx, candidate, nil, nil)
}

// BenchmarkCraft excludes the original offer even though the projected
// item has a new summary. A manual copy can lack both ID and seller.
func (r *Result) BenchmarkCraft(ctx context.Context, original Listing, finished *ItemSummary) (Benchmark, error) {
	if r == nil || original.Item == nil || r.IsOwn(original) || finished == nil || !strings.EqualFold(original.Item.BaseType, finished.BaseType) {
		return Benchmark{}, nil
	}
	changed := original
	changed.Item = finished
	return r.benchmark(ctx, changed, original.Item, nil)
}

func byAsk(a, b Listing) int {
	if a.Divine < b.Divine {
		return -1
	}
	if a.Divine > b.Divine {
		return 1
	}
	return 0
}

func (r *Result) benchmark(ctx context.Context, candidate Listing, original *ItemSummary, profiles map[*ItemSummary]profile) (Benchmark, error) {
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
	pm := profileOf(&mine, r.Item.Class)
	seen := map[string]bool{}
	pool := r.MarketListings()
	if !slices.IsSortedFunc(pool, byAsk) {
		pool = slices.Clone(pool)
		slices.SortStableFunc(pool, byAsk)
	}
	ls := make([]Listing, 0, len(pool))
	near := 0
	for _, l := range pool {
		if err := ctx.Err(); err != nil {
			return Benchmark{}, err
		}
		if l.Seller == "" || l.Item == nil || l.Item == candidate.Item || !validPrice(l.Divine) || l.fresh || l.Stuck || r.IsOwn(l) || l.Status == ListingDuplicate || l.Status == ListingBait || l.Status == ListingUnpriced || l.Status == ListingNotCompared {
			continue
		}
		// A manual copy has no listing ID. If an offer at its price might
		// be that same base, do not use it to support a projected gain.
		if original != nil && (l.Item == original || candidate.Seller == "" && (exactRareCopy(original, l.Item) || l.Divine == candidate.Divine && l.Item.Rarity == original.Rarity && strings.EqualFold(l.Item.BaseType, original.BaseType))) {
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
		pt := profiles[l.Item]
		if pt == nil {
			pt = listingProfile(&mine, l.Item, r.Item.Class)
			if profiles != nil {
				profiles[l.Item] = pt
			}
		}
		c := compareWith(r.Item.Class, &mine, l.Item, pm, pt)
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
	for _, l := range ls {
		if l.Cmp.Deficit+l.Cmp.Surplus <= LikeDistance+unitEpsilon {
			b.Peers = append(b.Peers, l)
		}
	}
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
	if original == nil && near >= 4 && e.Sets >= 0 && e.Sets < len(ls) && candidate.Divine < b.Low {
		// Remove the independent seller that drives the valuation. This
		// also excludes the candidate and the candidate's seller.
		remaining := slices.Delete(slices.Clone(ls), e.Sets, e.Sets+1)
		alt := estimatePoolWith(remaining, r.Item.Class, r.EstimatedAt, defaultParams())
		if alt.Basis == BasisSimilar && alt.Like >= 3 && validPrice(alt.Low) && alt.High >= alt.Low && alt.High <= alt.Low*WideSpreadRatio && (alt.Confidence == ConfidenceMedium || alt.Confidence == ConfidenceHigh) {
			b.WithoutAnchor = alt.Low
		}
	}
	return b, nil
}

// ProjectAddition keeps the listing's normalized properties for nonlocal
// additions. Changed local lines need real printed properties to back out
// the base. Missing inputs or unmatched new stats leave the roll unpriced.
func ProjectAddition(base, changed *parser.Item, original *ItemSummary, summarize func(*parser.Item) *ItemSummary) *ItemSummary {
	if base == nil || changed == nil || original == nil || summarize == nil || base.Class != changed.Class {
		return nil
	}
	added, removed := changedLines(changed.Mods, base.Mods)
	if len(removed) > 0 || len(added) == 0 {
		return nil
	}
	armour, weapon := itemKind(original, base.Class)
	local := false
	for _, m := range added {
		if isLocalLine(m.Text, armour, weapon) {
			local = true
		}
	}
	copy := *changed
	if local {
		props, ok := recomputeProps(base, changed)
		if !ok || armour && defencesDiffer(base.Properties, props) {
			return nil
		}
		copy.Properties = props
	}
	result := summarize(&copy)
	if result == nil {
		return nil
	}
	for _, m := range added {
		found := false
		for _, mod := range result.Mods {
			if mod.Text == m.Text && mod.StatID != "" {
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	if !local {
		result.Props = original.Props
	}
	if changed.Rarity == parser.RarityMagic {
		result.BaseType = original.BaseType
	}
	return result
}
