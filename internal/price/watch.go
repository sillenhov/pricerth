package price

import (
	"slices"
	"strings"
)

// OfferRule is a snapshot of the hard requirements on a gear search.
// Overrides that affect ranking never turn into hard minimums.
type OfferRule struct {
	Class, Base, Rarity string
	Corrupted           bool
	Required            []Minimum
}

type Minimum struct {
	ID, Label string
	Value     float64
	Property  bool
}

func (r *Result) OfferRule() *OfferRule {
	if r == nil || r.Item == nil || r.Mine == nil || r.FilterError != "" || r.Item.Unidentified || len(r.Filters) == 0 {
		return nil
	}
	s := r.Mine
	out := &OfferRule{Class: r.Item.Class, Base: s.BaseType, Rarity: s.Rarity, Corrupted: s.Corrupted}
	for _, row := range r.Filters {
		if row.base != "" {
			out.Base = row.base
			continue
		}
		if slices.ContainsFunc(r.filterChoices, func(c FilterChoice) bool { return c.ID == row.ID && c.Required }) {
			out.Required = append(out.Required, Minimum{row.ID, row.Label, row.value, row.property})
		}
	}
	if out.Base == "" || out.Rarity == "" || out.Class == "" {
		return nil
	}
	return out
}

func (rule OfferRule) Matches(class string, s *ItemSummary) bool {
	if s == nil || rule.Class != class || rule.Rarity != s.Rarity || rule.Base != s.BaseType || rule.Corrupted != s.Corrupted {
		return false
	}
	for _, m := range rule.Required {
		if !(FilterRow{ID: m.ID, value: m.Value, property: m.Property}).accepts(s) {
			return false
		}
	}
	return true
}

// Alert on the cheapest eligible ask in the returned pool, independently of
// the checked item's estimated resale value.
func (rule OfferRule) Lowest(r *Result) float64 {
	return rule.LowestEligible(r, nil)
}
func (rule OfferRule) LowestEligible(r *Result, eligible func(*ItemSummary) bool) float64 {
	if r == nil || r.Item == nil || r.FilterError != "" {
		return 0
	}
	var best float64
	for _, l := range r.MarketListings() {
		if r.IsOwn(l) || l.fresh || !validPrice(l.Divine) || l.Status == ListingBait || l.Status == ListingDuplicate || l.Status == ListingUnpriced || l.Status == ListingNotCompared {
			continue
		}
		if own := r.OwnListing; own != nil && own.Seller != "" && strings.EqualFold(l.Seller, own.Seller) {
			continue
		}
		if (best == 0 || l.Divine < best) && rule.Matches(r.Item.Class, l.Item) && (eligible == nil || eligible(l.Item)) {
			best = l.Divine
		}
	}
	return best
}
