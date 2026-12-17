package price

import "pricerth/internal/parser"

// UpgradeRule reuses search lock semantics on comparable properties and
// non-local affixes. A missing or unrecognized stat cannot be checked.
func UpgradeRule(class string, s *ItemSummary) *OfferRule {
	if s == nil || s.BaseType == "" || class == "" {
		return nil
	}
	r := &OfferRule{Class: class, Base: s.BaseType, Rarity: s.Rarity, Corrupted: s.Corrupted}
	it := &parser.Item{Class: class, Rarity: parser.Rarity(s.Rarity), BaseType: s.BaseType}
	for _, f := range filtersFor(it, s) {
		if f.LockOnly || f.base != "" {
			continue
		}
		r.Required = append(r.Required, Minimum{ID: f.ID, Label: f.Label, Property: f.property, Value: f.value})
	}
	if len(r.Required) == 0 || !r.Matches(class, s) {
		return nil
	}
	return r
}
