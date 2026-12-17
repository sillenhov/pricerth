package price

import "strings"

// Relaxations counts additional sellers in the original sample if exactly
// one requirement were lifted. A seller already matching all requirements
// cannot contribute a second time. No queries or weight changes are made.
func (r *Result) Relaxations(rows []FilterRow, draft []FilterChoice) map[string]int {
	var required []FilterRow
	for i, c := range draft {
		if i >= len(rows) || c.ID != rows[i].ID {
			return nil
		}
		if c.Required {
			required = append(required, rows[i])
		}
	}
	out := map[string]int{}
	if len(required) == 0 {
		return out
	}
	matches := map[string]bool{}
	misses := map[string]map[string]bool{}
	for _, l := range r.MarketListings() {
		if l.Item == nil || l.Seller == "" || r.IsOwn(l) || l.fresh || !validPrice(l.Divine) {
			continue
		}
		switch l.Status {
		case ListingBait, ListingDuplicate, ListingUnpriced, ListingNotCompared, ListingIncomparable:
			continue
		}
		if l.Cmp != nil && l.Cmp.Incomparable {
			continue
		}
		missing, n := "", 0
		for _, row := range required {
			if !row.accepts(l.Item) {
				missing = row.ID
				n++
				if n > 1 {
					break
				}
			}
		}
		seller := strings.ToLower(l.Seller)
		if n == 0 {
			matches[seller] = true
		}
		if n == 1 {
			if misses[missing] == nil {
				misses[missing] = map[string]bool{}
			}
			misses[missing][seller] = true
		}
	}
	for id, m := range misses {
		for seller := range m {
			if !matches[seller] {
				out[id]++
			}
		}
	}
	return out
}
