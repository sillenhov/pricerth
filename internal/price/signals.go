package price

import (
	"cmp"
	"slices"
	"strings"
)

// RollGroup compares asks with these exact minimums against close peers
// missing one minimum. All comparisons use one listing per known seller.
type RollGroup struct {
	Required                   []FilterRow
	Matches, Controls, Sellers int
	Low, Median, Other         float64
	Supported                  bool
}

func (r *Result) RollGroups() []RollGroup {
	peers := r.independentPeers(false)
	if len(peers) < 6 {
		return nil
	}
	type peer struct {
		price float64
		mask  uint64
	}
	var rows []FilterRow
	for _, f := range r.Filters {
		if !f.LockOnly && f.value != 0 && f.base == "" && len(rows) < 16 {
			rows = append(rows, f)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	var list []peer
	for _, l := range peers {
		if l.Cmp.Deficit+l.Cmp.Surplus > LikeDistance+unitEpsilon {
			continue
		}
		x := peer{price: l.Divine}
		for i, f := range rows {
			if f.accepts(l.Item) {
				x.mask |= 1 << i
			}
		}
		list = append(list, x)
	}
	if len(list) < 6 {
		return nil
	}
	var out []RollGroup
	check := func(indices ...int) {
		var full, other []float64
		for _, x := range list {
			misses := 0
			for _, i := range indices {
				if x.mask&(1<<i) == 0 {
					misses++
				}
			}
			switch misses {
			case 0:
				full = append(full, x.price)
			case 1:
				other = append(other, x.price)
			}
		}
		if len(full) == 0 || len(other) < 3 {
			return
		}
		slices.Sort(full)
		slices.Sort(other)
		a := RollGroup{Matches: len(full), Controls: len(other), Sellers: len(list), Low: quantile(full, .25), Median: quantile(full, .5), Other: quantile(other, .5)}
		a.Supported = len(full) >= 3 && a.Median >= a.Other*1.2 && a.Low > quantile(other, .75) && quantile(full, .75) <= 2*a.Low
		if !a.Supported && (len(full)*4 > len(list) || a.Median <= a.Other) {
			return
		}
		for _, i := range indices {
			a.Required = append(a.Required, rows[i])
		}
		out = append(out, a)
	}
	for i := range rows {
		check(i)
		for j := 0; j < i; j++ {
			check(j, i)
			for k := 0; k < j; k++ {
				check(k, j, i)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b RollGroup) int {
		if a.Supported != b.Supported {
			if a.Supported {
				return -1
			}
			return 1
		}
		if a.Supported {
			if d := cmp.Compare(min(b.Matches, b.Controls), min(a.Matches, a.Controls)); d != 0 {
				return d
			}
		}
		return cmp.Compare(len(b.Required), len(a.Required))
	})
	return out[:min(2, len(out))]
}

type CheaperAsk struct {
	Price  float64
	Reason string
}

// CheaperAsks explains the distinction between an excluded listing and
// an adjusted input. A cheap listing can contribute without setting price.
func (r *Result) CheaperAsks() []CheaperAsk {
	value, ok := r.Rates.ToDivine(r.Headline)
	if !ok || value <= 0 || r.Basis != BasisSimilar {
		return nil
	}
	var out []CheaperAsk
	for _, l := range r.MarketListings() {
		if !validPrice(l.Divine) || l.Divine >= value || l.Sets {
			continue
		}
		var why string
		switch {
		case r.IsOwn(l):
			why = "Excluded · your own listing"
		case l.Status == ListingDuplicate:
			why = "Excluded · duplicate listing"
		case l.Status == ListingBait:
			why = "Excluded · suspected price bait"
		case l.Status == ListingNotCompared || l.Status == ListingUnpriced || !inPool(l):
			why = "No usable comparison"
		case l.fresh:
			why = "Excluded · recent undercut"
		case l.Stuck:
			why = "Long-listed low ask"
		case l.Cmp.Deficit > CloseDeficit:
			why = "Weaker match"
		default:
			why = "Comparable ask · one of several inputs"
		}
		if !r.IsOwn(l) && strings.TrimSpace(l.Gap) != "" {
			why += " · " + l.Gap
		}
		out = append(out, CheaperAsk{l.Divine, why})
	}
	slices.SortStableFunc(out, func(a, b CheaperAsk) int { return cmp.Compare(a.Price, b.Price) })
	return out[:min(len(out), 5)]
}
