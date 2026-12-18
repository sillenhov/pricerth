package profit

import (
	"fmt"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
	"strings"
)

// Finished property targets always refer to the displayed item after
// the last action. Do not normalize its quality a second time.
func reaches(it *parser.Item, goal price.ItemTotals) bool {
	if len(goal) == 0 {
		return true
	}
	if it == nil {
		return false
	}
	totals := price.Totals(price.CandidateSummary(it, price.Deps{}), false)
	for k, v := range goal {
		if totals[k] < v {
			return false
		}
	}
	return true
}

func (p *plan) recipe(before price.Benchmark) (Choice, error) {
	o := p.offer
	c := Choice{Offer: o, Before: before}
	root := &position{item: o.Item, summary: o.Listing.Item, ask: before}
	remaining := 12
	r, err := p.execute(root, p.filters.Sequence, 0, &remaining)
	if e := p.ctx.Err(); e != nil {
		return Choice{}, e
	}
	if err != nil {
		c.Group = Missing
		c.Reason = err.Error()
		return c, nil
	}
	c.Steps, c.Outcomes = r.Steps, r.Outcomes
	c.Projected = example(r.Outcomes)
	c.Quote = score(o.Listing.Divine, 0, r, p.filters)
	classify(&c, p.filters)
	if len(c.Outcomes) == 1 && c.Outcomes[0].Next == nil && c.Outcomes[0].Probability == 1 && c.Projected != nil &&
		!slices.ContainsFunc(c.Steps, func(s Step) bool { return !preparationMaterial(s.Material) }) {
		child, err := p.state(c.Projected)
		if err != nil {
			return Choice{}, err
		}
		if child != nil {
			p.considerLead(before, c.Steps, child)
		}
	}
	return c, nil
}

// Exact recipes have no optimizer fallback. Every nonzero branch must
// legally support the remaining steps and stay within the hard budget.
func (p *plan) execute(n *position, names []string, spent float64, remaining *int) (Route, error) {
	var r Route
	for len(names) > 0 {
		if err := p.ctx.Err(); err != nil {
			return Route{}, err
		}
		first := names[0]
		var prep *craft.Preparation
		cap := price.Capacity(n.summary)
		for _, a := range craft.Preparations(n.item, cap) {
			quality := a.Material == cap.QualityMaterial
			socket := a.Material == "Artificer's Orb"
			if !strings.EqualFold(first, a.Material) && !(quality && strings.EqualFold(first, "Quality")) && !(socket && strings.EqualFold(first, "Socket")) {
				continue
			}
			if quality && !p.filters.Quality || socket && !p.filters.Sockets || !quality && !socket && !p.filters.Runes {
				return Route{}, fmt.Errorf("Enable the craft for %s.", first)
			}
			prep = &a
			break
		}
		if prep != nil {
			v, ok := p.finder.Cost(p.ctx, prep.Material)
			if !ok || !valid(v) {
				return Route{}, fmt.Errorf("Missing a price for %s.", prep.Material)
			}
			total := v * float64(prep.Count)
			spent += total
			if !p.within(spent) {
				return Route{}, fmt.Errorf("The recipe exceeds your budget at %s.", first)
			}
			r.Steps = append(r.Steps, Step{prep.Action, prep.Material, prep.Count, total, true, prep.UpperBound})
			child, e := p.state(prep.Item)
			if e != nil {
				return Route{}, e
			}
			if child == nil {
				return Route{}, fmt.Errorf("Cannot verify stats after %s.", first)
			}
			n = child
			names = names[1:]
			continue
		}
		if !p.filters.Slams || p.finder.Engine == nil {
			return Route{}, fmt.Errorf("%s is unavailable on this item with these craft settings.", first)
		}
		if *remaining <= 0 {
			return Route{}, fmt.Errorf("Too many branches to verify the exact recipe. Try a shorter sequence.")
		}
		*remaining--
		table, e := craft.CheckSlams(p.ctx, craft.Inputs{Engine: p.finder.Engine, Item: n.item, CurrencyCost: p.finder.Cost})
		if e != nil || !table.Capacity.Verified || table.Capacity.Prefixes != cap.Prefixes || table.Capacity.Suffixes != cap.Suffixes {
			return Route{}, fmt.Errorf("Cannot verify modifier slots for %s.", first)
		}
		for _, a := range table.Actions {
			if len(a.Uses) == 0 || len(a.Uses) > len(names) || !a.Known {
				continue
			}
			match := true
			for i, u := range a.Uses {
				if !strings.EqualFold(u.Name, names[i]) {
					match = false
					break
				}
			}
			if !match {
				continue
			}
			for _, u := range a.Uses {
				if !u.Known || !valid(u.Each) {
					return Route{}, fmt.Errorf("Missing a price for %s.", u.Name)
				}
				r.Steps = append(r.Steps, Step{u.Name, u.Name, 1, u.Each, true, false})
				spent += u.Each
			}
			if !p.within(spent) {
				return Route{}, fmt.Errorf("The recipe exceeds your budget at %s.", first)
			}
			tail := names[len(a.Uses):]
			for i, x := range a.Outcomes {
				if x.P == 0 {
					continue
				}
				it, e := table.Preview(a, i)
				if e != nil {
					return Route{}, fmt.Errorf("Cannot verify every outcome of %s.", first)
				}
				if props, ok := price.ProjectProperties(n.item, it); ok {
					it.Properties = props
				} else if cap.QualityMaterial != "" {
					return Route{}, fmt.Errorf("Unverified property change after %s.", first)
				}
				child, e := p.state(it)
				if e != nil {
					return Route{}, e
				}
				if child == nil || price.Capacity(child.summary).Used != cap.Used+1 {
					return Route{}, fmt.Errorf("Cannot verify the result of %s.", first)
				}
				o := Outcome{Probability: x.P, Item: it, Market: child.ask}
				if len(tail) > 0 {
					sub, e := p.execute(child, tail, spent, remaining)
					if e != nil {
						return Route{}, e
					}
					o.Next = &sub
				}
				r.Outcomes = append(r.Outcomes, o)
			}
			return r, nil
		}
		return Route{}, fmt.Errorf("No priced, legal action for %s. Check the sequence and the item.", first)
	}
	r.Outcomes = []Outcome{{Probability: 1, Item: n.item, Market: n.ask}}
	return r, nil
}

// A saved recipe contains names only. Recompute every quantity, price
// and legal next action on the actual starting item.
func RecipeNames(c Choice) []string {
	if c.Conditional() {
		return nil
	}
	out := make([]string, 0, len(c.Steps))
	for _, step := range c.Steps {
		out = append(out, step.Material)
	}
	return slices.Clip(out)
}
