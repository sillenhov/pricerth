package profit

import (
	"slices"
	"strings"

	"pricerth/internal/price"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

func recipeURL(c Criteria, league string) string {
	if league == "" {
		return ""
	}
	q := (Probe{Criteria: c, Finished: true}).query(Default())
	q.Query.SetFilter(trade.GroupMisc, "sanctified", trade.BoolFilter(false))
	return trade.SearchURLForQuery(league, q)
}

// A unique can have the same name on several upgrade stages. Require
// exactly one uncorrupted, unambiguous row for the requested base.
func indexedUnique(overview *sources.NinjaItemOverview, response *sources.Response, c Criteria, minimum int) float64 {
	if response == nil || response.Stale || overview == nil || overview.Core.Primary != "divine" {
		return 0
	}
	var result float64
	for _, line := range overview.Lines {
		if line.Corrupted || line.Variant != "" || line.Name != c.Name || line.BaseType != c.Base {
			continue
		}
		if result != 0 || !valid(line.PrimaryValue) || line.ListingCount < minimum {
			return 0
		}
		result = line.PrimaryValue
	}
	return result
}

type recipeKey struct{ class, name, base string }

func keyOf(c Criteria) recipeKey { return recipeKey{c.Class, c.Name, c.Base} }

// Reuse independent asks already available in the scan, including
// ingredients that do not match an equipment preset.
type recipeOffers map[recipeKey]map[string]float64

func newRecipeOffers() recipeOffers {
	o := recipeOffers{}
	for _, c := range taming {
		o[keyOf(c)] = nil
	}
	for _, r := range forgeRecipes {
		o[keyOf(r.item(false))], o[keyOf(r.item(true))] = nil, nil
	}
	return o
}

func (o recipeOffers) match(l price.Listing) (recipeKey, bool) {
	t := l.Item
	if o == nil || t == nil || t.Rarity != "Unique" || t.Corrupted || t.Sanctified || t.Mirrored || t.Uncertain || l.Seller == "" || l.Stack > 1 {
		return recipeKey{}, false
	}
	k := recipeKey{t.Class, t.Name, t.BaseType}
	_, ok := o[k]
	return k, ok
}

func (o recipeOffers) add(part recipeKey, l price.Listing) {
	if o[part] == nil {
		o[part] = map[string]float64{}
	}
	k := strings.ToLower(l.Seller)
	if v := o[part][k]; v == 0 || l.Divine < v {
		o[part][k] = l.Divine
	}
}

func (o recipeOffers) asks(c Criteria) []float64 {
	var asks []float64
	for _, v := range o[keyOf(c)] {
		asks = append(asks, v)
	}
	slices.Sort(asks)
	return asks
}
