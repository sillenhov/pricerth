package price

import (
	"slices"
	"strings"
)

// MarketEvidence describes sensitivity of this check, never a new search.
// Removing the price-setting seller is a stress test, not a second valuation.

type MarketEvidence struct {
	Independent, Close, CloseSellers, SameBase, BothDefences, MissingSeller, Excluded, Old int
	Hybrid                                                                                 bool
	Anchor                                                                                 *Listing
	Without, TypicalLow, TypicalHigh                                                       float64
	CloseAsks                                                                              []Listing
}

func (r *Result) IsOwn(l Listing) bool {
	if l.Status == ListingOwn {
		return true
	}
	own := r.OwnListing
	return own != nil && (own.ID != "" && own.ID == l.ID || own.Item != nil && own.Item == l.Item)
}
func (r *Result) MarketListings() []Listing {
	if len(r.Compared) > 0 {
		return r.Compared
	}
	for _, s := range r.Sources {
		if s.Source == SourceTrade && s.Err == nil && !s.Pending {
			return s.Entries
		}
	}
	return nil
}
func (r *Result) Evidence() MarketEvidence {
	var e MarketEvidence
	var ls []Listing
	sellers := map[string]bool{}
	closeSellers := map[string]bool{}
	if r.Mine != nil {
		e.Hybrid = propOf(r.Mine, "Energy Shield") > 0 && propOf(r.Mine, "Evasion Rating") > 0
	}
	for _, l := range r.MarketListings() {
		if r.IsOwn(l) || !validPrice(l.Divine) || l.Cmp != nil && l.Cmp.Incomparable || l.fresh {
			e.Excluded++
			continue
		}
		switch l.Status {
		case ListingBait, ListingDuplicate, ListingIncomparable, ListingUnpriced, ListingNotCompared:
			e.Excluded++
			continue
		}
		if l.Sets {
			a := l
			e.Anchor = &a
		}
		ls = append(ls, l)
		if l.Seller != "" {
			sellers[strings.ToLower(l.Seller)] = true
		} else {
			e.MissingSeller++
		}
		if !l.Indexed.IsZero() && r.EstimatedAt.Sub(l.Indexed) >= StuckAge {
			e.Old++
		}
		if l.Item != nil && r.Mine != nil {
			if strings.EqualFold(l.Item.BaseType, r.Mine.BaseType) && l.Item.BaseType != "" {
				e.SameBase++
			}
			if e.Hybrid && propOf(l.Item, "Energy Shield") >= .9*propOf(r.Mine, "Energy Shield") && propOf(l.Item, "Evasion Rating") >= .9*propOf(r.Mine, "Evasion Rating") {
				e.BothDefences++
			}
		}
		if l.Cmp != nil && l.Cmp.Deficit+l.Cmp.Surplus <= LikeDistance+unitEpsilon {
			e.Close++
			if l.Seller != "" {
				closeSellers[strings.ToLower(l.Seller)] = true
			}
			e.CloseAsks = append(e.CloseAsks, l)
		}
	}
	e.Independent = len(sellers)
	e.CloseSellers = len(closeSellers)
	if len(e.CloseAsks) > 0 {
		prices := make([]float64, len(e.CloseAsks))
		for i, l := range e.CloseAsks {
			prices[i] = l.Divine
		}
		slices.Sort(prices)
		if len(prices) >= 3 {
			e.TypicalLow, e.TypicalHigh = quantile(prices, .25), quantile(prices, .75)
		}
	}
	if e.Anchor != nil && r.Item != nil && r.Basis == BasisSimilar && !r.EstimatedAt.IsZero() {
		other := slices.DeleteFunc(ls, func(l Listing) bool { return l.Sets || l.Seller != "" && strings.EqualFold(l.Seller, e.Anchor.Seller) })
		for i := range other {
			other[i].Stuck = false
		}
		alt := estimatePoolWith(other, r.Item.Class, r.EstimatedAt, defaultParams())
		if alt.Basis == BasisSimilar && validPrice(alt.Value) {
			e.Without = alt.Value
		}
	}
	return e
}
