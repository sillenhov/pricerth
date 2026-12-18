package profit

import (
	"slices"
	"strings"

	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

var taming = [...]Criteria{
	{Class: "Rings", Base: "Two-Stone Ring", Name: "Berek's Grip", Rarity: "Unique"},
	{Class: "Rings", Base: "Two-Stone Ring", Name: "Berek's Pass", Rarity: "Unique"},
	{Class: "Rings", Base: "Two-Stone Ring", Name: "Berek's Respite", Rarity: "Unique"},
	{Class: "Rings", Base: "Prismatic Ring", Name: "The Taming", Rarity: "Unique"},
}

// RingPrices holds the three components followed by the finished ring.
// Only a user opening an individual link requests a trade search.
type RingPrices struct {
	Prices [4]float64
	Source string
}

func (r RingPrices) Item(i int) Criteria { return taming[i] }

func (r RingPrices) URL(i int, league string) string {
	if league == "" {
		return ""
	}
	q := (Probe{Criteria: r.Item(i), Finished: true}).query(Default())
	q.Query.SetFilter(trade.GroupMisc, "sanctified", trade.BoolFilter(false))
	return trade.SearchURLForQuery(league, q)
}

func ringIndex(overview *sources.NinjaItemOverview, response *sources.Response) [4]float64 {
	var result [4]float64
	if response == nil || response.Stale || overview == nil || overview.Core.Primary != "divine" {
		return result
	}
	for _, line := range overview.Lines {
		if line.Corrupted || line.Variant != "" {
			continue
		}
		for i, c := range taming {
			if line.Name != c.Name || line.BaseType != c.Base {
				continue
			}
			if result[i] != 0 || !valid(line.PrimaryValue) || line.ListingCount < 3 {
				return [4]float64{}
			}
			result[i] = line.PrimaryValue
		}
	}
	return result
}

type ringOffers [4]map[string]float64

func ringPart(l price.Listing) int {
	t := l.Item
	if t == nil || t.Rarity != "Unique" || t.Class != "Rings" || t.Corrupted || t.Sanctified || t.Mirrored || t.Uncertain || l.Seller == "" || l.Stack > 1 {
		return -1
	}
	return slices.IndexFunc(taming[:], func(c Criteria) bool { return t.Name == c.Name && t.BaseType == c.Base })
}

func (o *ringOffers) add(i int, l price.Listing) {
	if o[i] == nil {
		o[i] = map[string]float64{}
	}
	k := strings.ToLower(l.Seller)
	if v := o[i][k]; v == 0 || l.Divine < v {
		o[i][k] = l.Divine
	}
}

// Use the third independent ask for each ingredient and the cheapest
// competing result. With thin coverage only tighten the index estimate.
func (m *MarketReview) addTaming(offers ringOffers, index [4]float64, f Filters, band int) {
	if f.HighOnly || f.MinChance > 0 {
		return
	}
	r := &RingPrices{Prices: index, Source: "poe.ninja index"}
	var fresh [4]float64
	complete := true
	for i, sellers := range offers {
		var asks []float64
		for _, v := range sellers {
			asks = append(asks, v)
		}
		slices.Sort(asks)
		if len(asks) < 3 {
			complete = false
		}
		if i == 3 && len(asks) > 0 {
			fresh[i] = asks[0]
			if fresh[i] < index[i] {
				r.Prices[i], r.Source = fresh[i], "Index + recent asks"
			}
		} else if len(asks) >= 3 {
			fresh[i] = asks[2]
			if fresh[i] > index[i] && index[i] > 0 {
				r.Prices[i], r.Source = fresh[i], "Index + recent asks"
			}
		}
	}
	if complete {
		r.Prices, r.Source = fresh, "Recent asks · 3+ sellers per ring"
	}
	for _, v := range r.Prices {
		if !valid(v) {
			m.RecipeNote = "The Taming needs a fresh accessory index or three sellers per ring."
			return
		}
	}
	v := MarketLead{Buy: "Berek's rings", Sell: taming[3].Name, Rings: r, Cost: r.Prices[0] + r.Prices[1] + r.Prices[2], Proceeds: r.Prices[3] * .9}
	v.Profit = v.Proceeds - v.Cost
	v.ROI = v.Profit / v.Cost
	if !v.fits(f, band) {
		m.RecipeNote = "The Taming missed your limits after a 10% resale allowance."
		return
	}
	m.Leads = append(slices.Clone(m.Leads), v)
	m.RecipeNote = "The Taming · " + r.Source
}
