package price

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"pricerth/internal/modvalue"
)

// Standouts describes the observed pool, including weaker items. Scarcity
// in a filtered search is not evidence that a buyer will pay a premium.
type Standouts struct {
	Sellers int
	Rolls   []RollRank
	Pair    [2]string
	Both    int
}
type RollRank struct {
	Name            string
	Amount          float64
	Below, WithStat int
}

func (r *Result) Standouts() Standouts {
	peers := r.independentPeers(false)
	out := Standouts{Sellers: len(peers)}
	if len(peers) < 8 {
		return out
	}
	mine := profileOf(r.Mine, r.Item.Class)
	var others []profile
	for _, l := range peers {
		others = append(others, listingProfile(r.Mine, l.Item, r.Item.Class))
	}
	keys := slices.Sorted(maps.Keys(mine))
	var useful []string
	names := map[string]string{}
	for _, k := range keys {
		x := mine[k]
		if x.Amount <= 0 || x.Units <= 0 || x.Role == modvalue.Minor || k == openSlotsKey || k == socketsKey || x.Flag || len(x.Nums) > 1 {
			continue
		}
		name := gapName(k, x.Label)
		if name == "" || strings.Contains(name, "#") {
			continue
		}
		names[k] = name
		rank := RollRank{Name: name, Amount: x.Amount}
		near := 0
		for _, other := range others {
			if y := other[k].Amount; y > 0 {
				rank.WithStat++
				if y < x.Amount {
					rank.Below++
				}
				if y >= .9*x.Amount {
					near++
				}
			}
		}
		// Ties never count as weaker and absent stats don't inflate a rank.
		if rank.WithStat >= 8 && rank.Below*10 >= 9*rank.WithStat {
			out.Rolls = append(out.Rolls, rank)
		}
		if near >= 3 {
			useful = append(useful, k)
		}
	}
	slices.SortStableFunc(out.Rolls, func(a, b RollRank) int { return cmp.Compare(b.Below*a.WithStat, a.Below*b.WithStat) })
	best := 0.
	for i, a := range useful {
		for _, b := range useful[i+1:] {
			if names[a] == names[b] {
				continue
			}
			both := 0
			for _, other := range others {
				if other[a].Amount >= .9*mine[a].Amount && other[b].Amount >= .9*mine[b].Amount {
					both++
				}
			}
			if both > 1 {
				continue
			}
			score := mine[a].Units + mine[b].Units
			if score > best {
				best = score
				out.Pair = [2]string{names[a], names[b]}
				out.Both = both
			}
		}
	}
	return out
}
