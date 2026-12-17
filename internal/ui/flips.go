package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

type flip struct {
	item                                             candidate
	action, example                                  string
	cost, unchanged, value, chance, coverage, margin float64
	near                                             int
}
type flipScan struct {
	source                                           *price.Result
	budget, minimum                                  float64
	checked, actions, unsupported, excluded, limited int
	picks                                            []flip
}

func (f *flip) viable() bool {
	f.margin = f.value - f.item.cost - f.cost
	return f.coverage >= .8-1e-9 && f.chance >= .5-1e-9 && f.margin > 1e-8 && f.value > f.unchanged+f.cost+1e-8
}
func addition(a craft.CraftAction) bool {
	if a.Offers != 1 || a.Evidence != "Verified" || !a.Known || a.Cost <= 0 || !finite(a.Cost) || len(a.Outcomes) == 0 {
		return false
	}
	mass := 0.
	for _, o := range a.Outcomes {
		if !finite(o.P) || o.P < 0 || o.Added == nil || o.Removed != -1 {
			return false
		}
		mass += o.P
	}
	return mass > 0 && mass <= 1+1e-8
}

func (s *flipScan) run(ctx context.Context, planner *craft.TargetPlanner, entries []candidate, summarize summarizeItem) error {
	if s.source == nil || s.source.Item == nil || planner == nil || summarize == nil {
		return fmt.Errorf("Open a craftable item and wait for its available steps.")
	}
	entries = slices.Clone(entries)
	slices.SortStableFunc(entries, func(a, b candidate) int { return cmp.Compare(a.cost, b.cost) })
	for _, c := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if c.item == nil || c.cost <= 0 || !finite(c.cost) || c.item.Class != s.source.Item.Class || (s.budget > 0 && c.cost >= s.budget) {
			s.excluded++
			continue
		}
		var original price.Listing
		if c.offer != nil {
			original = *c.offer
			if original.Seller == "" || s.source.IsOwn(original) || original.Stuck || s.source.OwnListing != nil && strings.EqualFold(s.source.OwnListing.Seller, original.Seller) {
				s.excluded++
				continue
			}
		} else {
			original = price.Listing{Item: summarize(c.item), Divine: c.cost}
		}
		if original.Item == nil || original.Item.BaseType == "" {
			s.excluded++
			continue
		}
		if s.checked >= 8 {
			s.limited++
			continue
		}
		p, err := planner.ForItem(ctx, c.item)
		if err != nil {
			s.excluded++
			continue
		}
		s.checked++
		unchanged, err := s.source.BenchmarkOffer(ctx, original)
		if err != nil {
			return err
		}
		actions, err := p.Actions(ctx, nil)
		if err != nil {
			return err
		}
		// Cover guaranteed additions first. Skip large tables as a whole,
		// never infer an action's odds from a truncated sample.
		slices.SortStableFunc(actions, func(a, b craft.CraftAction) int {
			if n := cmp.Compare(len(a.Outcomes), len(b.Outcomes)); n != 0 {
				return n
			}
			return cmp.Compare(a.Cost, b.Cost)
		})
		remaining := 384
		var best flip
		for _, a := range actions {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if !addition(a) || s.budget > 0 && a.Cost+c.cost > s.budget+1e-10 {
				continue
			}
			if len(a.Outcomes) > remaining {
				s.limited++
				continue
			}
			remaining -= len(a.Outcomes)
			s.actions++
			name, _, _ := strings.Cut(a.Name, "\n")
			f := flip{item: c, action: name, cost: a.Cost, unchanged: unchanged.Low}
			likeliest := 0.
			for i, o := range a.Outcomes {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if o.P == 0 {
					continue
				}
				preview, err := p.Preview(a, i)
				if err != nil {
					continue
				}
				result := price.ProjectAddition(c.item, preview, original.Item, summarize)
				b, err := s.source.BenchmarkCraft(ctx, original, result)
				if err != nil {
					return err
				}
				if !b.Supported {
					continue
				}
				// Unknown rolls contribute zero to both value and probability.
				f.value += o.P * b.Low
				f.coverage += o.P
				if f.near == 0 || b.Near < f.near {
					f.near = b.Near
				}
				if b.Low > c.cost+a.Cost+1e-8 {
					f.chance += o.P
					if o.P > likeliest {
						f.example = p.OutcomeLabel(a, i)
						likeliest = o.P
					}
				}
			}
			if f.coverage < .8-1e-9 {
				s.unsupported++
			}
			if f.viable() && f.margin+1e-8 >= s.minimum && f.margin > best.margin {
				best = f
			}
		}
		if best.margin > 0 {
			s.picks = append(s.picks, best)
		}
	}
	slices.SortStableFunc(s.picks, func(a, b flip) int { return cmp.Compare(b.margin, a.margin) })
	return ctx.Err()
}
func (vm *viewModel) scanFlips() {
	d := &vm.desk.deals
	budget, e := readAmount(d.budget)
	minimum, e2 := readAmount(d.minimum)
	if e != nil || e2 != nil {
		vm.desk.problem = "Enter nonnegative costs in divine."
		vm.redraw()
		return
	}
	entries, p, summarize := vm.candidates(), vm.plannerForItem(), vm.summarize
	report := &flipScan{source: vm.candidateSource(), budget: budget, minimum: minimum}
	d.flips, d.crafting = nil, true
	vm.runJob("Comparing the cost of buying and crafting…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err := report.run(ctx, p, entries, summarize)
		return func() { d.flips = report }, err
	})
}

func (vm *viewModel) flipRows() []formRow {
	d := &vm.desk.deals
	r := []formRow{heading("Buy and improve"), hint("Up to 8 low-cost bases. Only single steps that keep all existing modifiers. Verified roll tables, representative tier values and at least 3 independent close sellers per priced result."), hint("Compare low asking prices with purchase plus materials. Unpriced rolls count as zero. A resale is never guaranteed.")}
	s := d.flips
	if s == nil || s.source != vm.candidateSource() {
		return append(r, hint("Choose Find profitable crafts to check these offers and material costs."))
	}
	budget, e := readAmount(d.budget)
	minimum, e2 := readAmount(d.minimum)
	if e != nil || e2 != nil || budget != s.budget || minimum != s.minimum {
		return append(r, warning("Budget or minimum changed. Run the craft scan again."))
	}
	r = append(r, fact("Bases checked", count(s.checked)), fact("Affordable crafts compared", count(s.actions)), fact("Too few priced rolls", count(s.unsupported)), fact("Unavailable or over budget", count(s.excluded)))
	if s.limited > 0 {
		r = append(r, hint("Search limit reached. Some offers or large roll tables were skipped."))
	}
	if len(s.picks) == 0 {
		return append(r, hint("No craft cleared the minimum with 80% of rolls priced and at least a 50% chance of beating total cost. Try a complete advanced copy with an asking price."))
	}
	for _, x := range s.picks {
		r = append(r, heading(x.item.name), fact("Estimated margin", vm.targetCost(x.margin)), fact("1 · Buy", vm.targetCost(x.item.cost)), fact("2 · "+x.action, vm.targetCost(x.cost)), fact("Total at risk", vm.targetCost(x.item.cost+x.cost)), fact("Weighted low asks", vm.targetCost(x.value)), fact("Rolls above total cost", targetChance(x.chance)), fact("Price coverage", targetChance(x.coverage)), fact("Minimum close sellers", count(x.near)))
		if x.unchanged > 0 {
			r = append(r, fact("Low estimate before crafting", vm.targetCost(x.unchanged)))
		} else {
			r = append(r, hint("No independent price for the unchanged base. Compare selling it as-is before spending."))
		}
		if x.example != "" {
			r = append(r, hint("Example winning roll · "+x.example))
		}
		r = append(r, buttons(button("Explore this base", func() { vm.changePage("Recreate"); vm.recreateFrom(&x.item) })))
	}
	return r
}
