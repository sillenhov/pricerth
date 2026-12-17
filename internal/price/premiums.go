package price

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"pricerth/internal/modvalue"
)

// Premium is a contrast between independent groups of close asks. It does
// not identify a causal effect. Correlated signals must never be added up.
type Premium struct {
	Base                 string
	Pair                 [2]string
	Matched, Others      int
	Low, Median, Typical float64
}

func (p Premium) Label() string {
	if p.Base != "" {
		return p.Base
	}
	return strings.Join(p.Pair[:], " + ")
}
func (p Premium) MatchesGoal(goals map[string]float64) bool {
	for k, v := range goals {
		if v > 0 && (strings.EqualFold(k, p.Pair[0]) || strings.EqualFold(k, p.Pair[1])) {
			return true
		}
	}
	return false
}

func (r *Result) independentPeers(closeOnly bool) map[string]Listing {
	if r == nil || r.Mine == nil || r.Item == nil || r.Mine.BaseType == "" || (r.Mine.Rarity != "Rare" && r.Mine.Rarity != "Magic") {
		return nil
	}
	m := r.Mine
	// Use the cheapest comparable listing per seller across both groups.
	by := map[string]Listing{}
	for _, l := range r.Compared {
		if !inPool(l) || l.Item == nil || !validPrice(l.Divine) || l.Item.BaseType == "" || l.Item.Rarity != m.Rarity || l.Item.Corrupted != m.Corrupted ||
			l.fresh || l.Stuck || l.Seller == "" || r.IsOwn(l) || r.OwnListing != nil && strings.EqualFold(r.OwnListing.Seller, l.Seller) {
			continue
		}
		if closeOnly && l.Cmp.Deficit+l.Cmp.Surplus > LikeDistance+unitEpsilon || !closeOnly && !strings.EqualFold(m.BaseType, l.Item.BaseType) {
			continue
		}
		switch l.Status {
		case ListingDuplicate, ListingBait, ListingNotCompared:
			continue
		}
		id := strings.ToLower(l.Seller)
		if old, ok := by[id]; !ok || old.Divine > l.Divine {
			by[id] = l
		}
	}
	return by
}

func (r *Result) Premiums() []Premium {
	by := r.independentPeers(true)
	if len(by) < 6 {
		return nil
	}
	m := r.Mine
	type peer struct {
		same  bool
		ask   float64
		stats profile
	}
	var peers []peer
	for _, l := range by {
		peers = append(peers, peer{strings.EqualFold(m.BaseType, l.Item.BaseType), l.Divine, listingProfile(m, l.Item, r.Item.Class)})
	}
	stats := profileOf(m, r.Item.Class)
	keys := slices.Sorted(maps.Keys(stats))
	keys = slices.DeleteFunc(keys, func(k string) bool {
		v := stats[k]
		return v.Amount <= 0 || v.Units <= 0 || v.Role == modvalue.Minor || k == openSlotsKey || k == socketsKey
	})
	var out []Premium
	compare := func(p Premium, a, b string) {
		var high, other []float64
		for _, l := range peers {
			same := l.same
			if a != "" {
				if !same {
					continue
				}
				x, y := l.stats[a].Amount/stats[a].Amount, l.stats[b].Amount/stats[b].Amount
				// Compare against a similar item with just one strong stat.
				if max(x, y) < .9 || max(x, y) > 1.15 {
					continue
				}
				same = min(x, y) >= .9
			}
			if same {
				high = append(high, l.ask)
			} else {
				other = append(other, l.ask)
			}
		}
		if len(high) < 3 || len(other) < 3 {
			return
		}
		slices.Sort(high)
		slices.Sort(other)
		p.Matched, p.Others = len(high), len(other)
		p.Low, p.Median, p.Typical = quantile(high, .25), quantile(high, .5), quantile(other, .5)
		if p.Median >= 1.2*p.Typical && p.Low > quantile(other, .75) && quantile(high, .75) <= 2*p.Low {
			out = append(out, p)
		}
	}
	compare(Premium{Base: m.BaseType}, "", "")
	for i, a := range keys {
		for _, b := range keys[i+1:] {
			compare(Premium{Pair: [2]string{gapName(a, stats[a].Label), gapName(b, stats[b].Label)}}, a, b)
		}
	}
	// Prefer support over the largest observed price difference.
	slices.SortStableFunc(out, func(a, b Premium) int { return cmp.Compare(min(b.Matched, b.Others), min(a.Matched, a.Others)) })
	return out
}
