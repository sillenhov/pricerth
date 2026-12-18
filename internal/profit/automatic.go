package profit

import (
	"cmp"
	"slices"
	"strings"

	"pricerth/internal/price"
)

// Opportunity compares one purchase across the two sources. Prices use
// divines. Spend is the maximum cash required, including every branch.
type Opportunity struct {
	Listing     *Choice
	Market      *MarketLead
	Name        string
	Spend, Gain float64
}

// Ranked compares the conservative net gain from a single deal. Never
// multiply observed supply, assume a buyer for a speculative listing or
// give an expensive branch credit for the average cost of its materials.
func (r *Report) Ranked(budget price.Amount) []Opportunity {
	cap, ok := r.Rates.ToDivine(budget)
	if !ok || !valid(cap) {
		return nil
	}
	var ranked []Opportunity
	add := func(o Opportunity) {
		if valid(o.Gain) && valid(o.Spend) && o.Spend <= cap+1e-9 {
			ranked = append(ranked, o)
		}
	}
	for i := range r.Results {
		c := &r.Results[i]
		q, l := c.Quote, c.Offer.Listing
		if c.Group != Recommended || !q.Known || !q.Complete || l.Item == nil || !valid(l.Divine) || q.MaxCost < 0 {
			continue
		}
		name := strings.TrimSpace(l.Item.Name + " " + l.Item.BaseType)
		add(Opportunity{Listing: c, Name: name, Spend: l.Divine + q.MaxCost, Gain: q.Conservative})
	}
	for i := range r.Markets.Leads {
		v := &r.Markets.Leads[i]
		name := v.Sell
		if v.Forge != nil {
			name = v.Buy
		}
		add(Opportunity{Market: v, Name: name, Spend: v.Cost, Gain: v.Profit})
	}
	slices.SortStableFunc(ranked, func(a, b Opportunity) int {
		return cmp.Or(cmp.Compare(b.Gain, a.Gain), cmp.Compare(a.Spend, b.Spend), cmp.Compare(a.Name, b.Name))
	})
	return ranked
}

const minRecipeSellers = 3

func (v MarketLead) recipeItems() []Criteria {
	switch {
	case v.Forge != nil:
		return []Criteria{v.Forge.item(false), v.Forge.item(true)}
	case v.Rings != nil:
		return taming[:]
	}
	return nil
}

// Sample the most profitable affordable recipe. Leave room for every
// preset's first search, even if the recipe requires several purchases.
func (m MarketReview) bestRecipe(room int) []Criteria {
	var best []Criteria
	var gain float64
	for _, v := range m.Leads {
		if items := v.recipeItems(); len(items) > 0 && len(items) <= room && v.Profit > gain {
			gain, best = v.Profit, items
		}
	}
	return best
}

// Reprice after gathering live offers. A completed search with too few
// independent sellers invalidates an index quote. Failed or skipped requests
// remain unconfirmed. Keep the early preview immutable.
func (l Local) withRecipes(offers recipeOffers, rates price.Rates, f Filters) MarketReview {
	m := *l.Markets
	m.Leads = slices.Clone(m.Leads)
	m.addTaming(offers, l.ringIndex, f, l.Band)
	m.addForges(offers, rates, f, l.Band)
	if len(l.recipeIDs) == 0 {
		return m
	}
	m.Leads = slices.DeleteFunc(m.Leads, func(v MarketLead) bool {
		for _, c := range v.recipeItems() {
			if _, read := l.recipeIDs[keyOf(c)]; read && len(offers[keyOf(c)]) < minRecipeSellers {
				return true
			}
		}
		return false
	})
	for i, v := range m.Leads {
		items := v.recipeItems()
		m.Leads[i].CheckedAsks = len(items) > 0 && !slices.ContainsFunc(items, func(c Criteria) bool {
			_, read := l.recipeIDs[keyOf(c)]
			return !read
		})
	}
	return m
}
