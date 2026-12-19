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
	Listing *Choice
	Market  *MarketLead
	// Buy contains the individual instant buyouts for this route, in order.
	// An exchange quote or an unverified price index has no merchant.
	Buy         []price.Listing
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
		o := Opportunity{Listing: c, Name: name, Spend: l.Divine + q.MaxCost, Gain: q.Conservative}
		if c.Offer.InstantBuyout() && !c.Offer.EvidenceOnly {
			o.Buy = []price.Listing{l}
		}
		add(o)
	}
	for i := range r.Markets.Leads {
		v := &r.Markets.Leads[i]
		if buys := r.recipeBuys(*v); len(buys) != 0 {
			for _, o := range buys {
				add(o)
			}
			continue
		}
		// A market-wide forge price is useful for choosing a recipe to
		// check, but cannot justify buying a particular item.
		if v.Forge != nil {
			continue
		}
		name := v.Buy
		if name == "" {
			name = v.Sell
		}
		add(Opportunity{Market: v, Name: name, Spend: v.Cost, Gain: v.Profit})
	}
	slices.SortStableFunc(ranked, func(a, b Opportunity) int {
		return cmp.Or(cmp.Compare(b.Gain, a.Gain), cmp.Compare(a.Spend, b.Spend), cmp.Compare(a.Name, b.Name))
	})
	// A base may also pass an equipment preset. Show its best route once.
	seen := map[string]bool{}
	return slices.DeleteFunc(ranked, func(o Opportunity) bool {
		if len(o.Buy) != 1 {
			return false
		}
		id := o.Buy[0].ID
		dup := seen[id]
		seen[id] = true
		return dup
	})
}

// Keep the conservative index and the original seller tests intact. Only
// use stock from the completed recipe searches, capped at the modeled ask.
func (r *Report) recipeBuys(v MarketLead) []Opportunity {
	if !v.CheckedAsks {
		return nil
	}
	var out []Opportunity
	add := func(lead MarketLead, buy []price.Listing) {
		lead.Profit = lead.Proceeds - lead.Cost
		lead.ROI = lead.Profit / lead.Cost
		out = append(out, Opportunity{Market: &lead, Name: lead.Buy, Buy: buy, Spend: lead.Cost, Gain: lead.Profit})
	}
	if v.Forge != nil {
		ex := r.Rates.ExaltedPerDivine
		if !valid(ex) || !valid(v.Forge.index) {
			return nil
		}
		for _, l := range r.recipeStock {
			p := *v.Forge
			if l.Item == nil || l.Item.Name != p.Name || l.Item.BaseType != p.Base ||
				!valid(l.Divine) || l.Divine > p.Start+1e-9 || l.UnreliableAsk() {
				continue
			}
			p.Evidence = r.forgeEvidence(p, l)
			if p.Evidence == nil {
				continue
			}
			p.Start = l.Divine
			lead := v
			lead.Forge, lead.Cost = &p, p.Start+p.Ore+p.Crest
			lead.Proceeds = forgeProceeds(p.Evidence.ResaleLimit, ex)
			if lead.Proceeds+1e-9 >= 2*lead.Cost {
				add(lead, []price.Listing{l})
			}
		}
	} else if v.Rings != nil {
		p := *v.Rings
		var buy []price.Listing
		v.Cost = 0
		for i := range 3 {
			var best price.Listing
			c := p.Item(i)
			for _, l := range r.recipeStock {
				if l.Item.Name == c.Name && l.Item.BaseType == c.Base && l.Divine <= p.Prices[i]+1e-9 && (best.ID == "" || l.Divine < best.Divine) {
					best = l
				}
			}
			if best.ID == "" {
				return nil
			}
			buy = append(buy, best)
			p.Prices[i] = best.Divine
			v.Cost += best.Divine
		}
		v.Rings = &p
		add(v, buy)
	}
	return out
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
	if f.Category.recipe("Rings") {
		m.addTaming(offers, l.ringIndex, f, l.Band)
	}
	if f.Category.forge(AllTypes) {
		m.addForges(offers, rates, f, l.Band)
	}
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
