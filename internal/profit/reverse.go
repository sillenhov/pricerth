package profit

import (
	"cmp"
	"slices"
	"strings"

	"pricerth/internal/price"
)

// Work backwards from independently listed finishes. The coarse room
// for materials is used only to order work. An actual recommendation
// needs the full modifier comparison and a paid, legal route.
type finishIndex map[price.StageKey][]price.Listing

func finishes(peers []price.Listing) finishIndex {
	out := finishIndex{}
	for _, l := range peers {
		if l.Item == nil || l.Seller == "" || !l.Item.SlotsKnown || l.UnreliableAsk() {
			continue
		}
		key := price.StageOf(l.Item)
		out[key] = append(out[key], l)
	}
	for k, asks := range out {
		slices.SortStableFunc(asks, func(a, b price.Listing) int { return cmp.Compare(a.Divine, b.Divine) })
		seen := map[string]bool{}
		asks = slices.DeleteFunc(asks, func(l price.Listing) bool {
			seller := strings.ToLower(l.Seller)
			if seen[seller] {
				return true
			}
			seen[seller] = true
			return false
		})
		if len(asks) < 3 {
			delete(out, k)
		} else {
			out[k] = asks
		}
	}
	return out
}

func (index finishIndex) margin(o price.Listing, f Filters) float64 {
	from := price.StageOf(o.Item)
	start := price.Capacity(o.Item)
	best := 0.
	for to, asks := range index {
		if from.Base != to.Base || to.Quality < from.Quality || to.Sockets < from.Sockets {
			continue
		}
		if to.Quality != from.Quality && (!f.Quality || to.Quality != 20 || start.QualityRoom == 0) ||
			to.Sockets != from.Sockets && (!f.Sockets || to.Sockets > from.Sockets+start.SocketRoom) ||
			to.Runes != from.Runes && !f.Runes {
			continue
		}
		if to.Rarity != from.Rarity || to.Prefixes != from.Prefixes || to.Suffixes != from.Suffixes {
			if !f.Slams || to.Rarity != "Rare" || price.Capacity(asks[0].Item).Used <= start.Used {
				continue
			}
			if from.Rarity == "Rare" && (to.Prefixes > from.Prefixes || to.Suffixes > from.Suffixes) {
				continue
			}
		}
		floor := 0.
		sellers := 0
		for _, a := range asks {
			if strings.EqualFold(a.Seller, o.Seller) || o.ID != "" && a.ID == o.ID {
				continue
			}
			if sellers == 0 {
				floor = a.Divine
			}
			sellers++
			if sellers == 3 {
				break
			}
		}
		if sellers == 3 {
			best = max(best, min(floor-f.MinProfit, floor/(1+f.MinROI))-o.Divine)
		}
	}
	return best
}
