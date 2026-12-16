package price

import "strings"

// ListingPrices uses the same range and caps as the headline, per item.
// Equal tiers are meaningful when a competitor already sets the lowest ask.
type ListingPrices struct {
	Quick   float64 `json:"quickDivine"`
	Fair    float64 `json:"fairDivine"`
	Patient float64 `json:"patientDivine"`
	Sellers int     `json:"sellers"`
}

func listingPrices(res *Result) *ListingPrices {
	if res.HeadlineSource != SourceTrade || res.BoundKind != BoundNone || res.BetterBound || len(res.Cautions) > 0 ||
		(res.Confidence != ConfidenceHigh && res.Confidence != ConfidenceMedium) {
		return nil
	}
	sellers := map[string]bool{}
	add := func(l Listing) {
		if l.Status == ListingUsed && !l.fresh && !l.Stuck && l.Seller != "" {
			sellers[strings.ToLower(l.Seller)] = true
		}
	}
	switch res.Basis {
	case BasisSimilar:
		if res.Like < 3 {
			return nil
		}
		for _, l := range res.Compared {
			if inPool(l) && l.Cmp.Deficit+l.Cmp.Surplus <= LikeDistance+unitEpsilon {
				add(l)
			}
		}
	case BasisAsks:
		for _, s := range res.Sources {
			if s.Source == SourceTrade && s.Err == nil && !s.Pending {
				for _, l := range s.Entries {
					add(l)
				}
			}
		}
	default:
		return nil
	}
	if len(sellers) < 3 {
		return nil
	}
	lo, okL := res.Rates.ToDivine(res.Low)
	fair, okF := res.Rates.ToDivine(res.Headline)
	hi, okH := res.Rates.ToDivine(res.High)
	if !okL || !okF || !okH || !validPrice(lo) || !validPrice(fair) || !validPrice(hi) || lo > fair || hi < fair {
		return nil
	}
	if res.Rates.ExaltedPerDivine > 0 {
		lo = max(lo, 1/res.Rates.ExaltedPerDivine)
	}
	if lo > fair || hi <= lo*(1+unitEpsilon) || hi > lo*WideSpreadRatio*(1+unitEpsilon) {
		return nil
	}
	return &ListingPrices{Quick: lo, Fair: fair, Patient: hi, Sellers: len(sellers)}
}
