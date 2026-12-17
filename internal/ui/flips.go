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
	recovered                                        float64
	first                                            string
	setupCost                                        float64
	item                                             candidate
	action, example                                  string
	cost, unchanged, value, chance, coverage, margin float64
	near                                             int
}
type flipScan struct {
	alternatives                                     [][]flip
	chains                                           int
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
	return mass >= 1-1e-8 && mass <= 1+1e-8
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
		routes, err := s.evaluate(ctx, p, c, original, summarize, nil, unchanged.Low)
		if err != nil {
			return err
		}
		var best flip
		var eligible []flip
		for _, f := range routes {
			if f.viable() && f.margin+1e-8 >= s.minimum {
				eligible = append(eligible, f)
				if f.margin > best.margin {
					best = f
				}
			}
		}
		if len(eligible) > 0 {
			s.alternatives = append(s.alternatives, eligible)
		}
		if best.margin > 0 {
			s.picks = append(s.picks, best)
		}
	}
	slices.SortStableFunc(s.picks, func(a, b flip) int { return cmp.Compare(b.margin, a.margin) })
	return ctx.Err()
}

// Compare complete outcome tables. A second action is allowed only after
// a verified, deterministic addition. Rebuild the catalogue from that
// exact representative item so new conflicts and slots apply.
func (s *flipScan) evaluate(ctx context.Context, p *craft.TargetPlanner, c candidate, original price.Listing, summarize summarizeItem, keep []string, unchanged float64) ([]flip, error) {
	var all []flip
	type setup struct {
		action craft.CraftAction
		value  float64
	}
	var setups []setup
	pass := func(p *craft.TargetPlanner, first *craft.CraftAction, limit int) error {
		actions, err := p.Actions(ctx, keep)
		if err != nil {
			return err
		}
		slices.SortStableFunc(actions, func(a, b craft.CraftAction) int {
			if n := cmp.Compare(len(a.Outcomes), len(b.Outcomes)); n != 0 {
				return n
			}
			return cmp.Compare(a.Cost, b.Cost)
		})
		for _, a := range actions {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !addition(a) {
				continue
			}
			f := flip{item: c, action: a.Name, cost: a.Cost, unchanged: unchanged}
			if first != nil {
				f.first, f.setupCost = first.Name, first.Cost
				f.cost += first.Cost
			}
			if s.budget > 0 && c.cost+f.cost > s.budget+1e-10 {
				continue
			}
			if len(a.Outcomes) > limit {
				s.limited++
				continue
			}
			limit -= len(a.Outcomes)
			s.actions++
			if first != nil {
				s.chains++
			}
			likeliest := 0.
			for i, o := range a.Outcomes {
				if err := ctx.Err(); err != nil {
					return err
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
				f.value += o.P * b.Low
				f.coverage += o.P
				if b.Low >= c.cost+f.cost {
					f.recovered += o.P
				}
				if f.near == 0 || b.Near < f.near {
					f.near = b.Near
				}
				if b.Low > max(unchanged, c.cost)+f.cost+1e-8 {
					f.chance += o.P
					if o.P > likeliest {
						f.example = p.OutcomeLabel(a, i)
						likeliest = o.P
					}
				}
			}
			f.margin = f.value - c.cost - f.cost
			if f.coverage < .8-1e-9 {
				s.unsupported++
			}
			all = append(all, f)
			if first == nil && len(a.Outcomes) == 1 && (s.budget == 0 || c.cost+a.Cost < s.budget) {
				setups = append(setups, setup{a, f.value - f.cost})
			}
		}
		return ctx.Err()
	}
	if err := pass(p, nil, 384); err != nil {
		return nil, err
	}
	slices.SortStableFunc(setups, func(a, b setup) int { return cmp.Compare(b.value, a.value) })
	const capSetups = 3
	s.limited += max(0, len(setups)-capSetups)
	for _, x := range setups[:min(len(setups), capSetups)] {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		preview, err := p.Preview(x.action, 0)
		if err != nil {
			continue
		}
		next, err := p.ForItem(ctx, preview)
		if err != nil {
			continue
		}
		if err := pass(next, &x.action, 256); err != nil {
			return nil, err
		}
	}
	return all, ctx.Err()
}

func costSteps(f flip, n int, amount func(float64) string) []formRow {
	var rows []formRow
	add := func(name string, cost float64) {
		title, detail, _ := strings.Cut(name, "\n")
		rows = append(rows, fact(count(n)+" · "+title, amount(cost)))
		if detail != "" {
			rows = append(rows, hint(detail))
		}
		n++
	}
	if f.first != "" {
		add(f.first, f.setupCost)
	}
	add(f.action, f.cost-f.setupCost)
	return rows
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
	d.flips, d.crafting, d.pob = nil, true, false
	vm.runJob("Comparing the cost of buying and crafting…", func(ctx context.Context) (func(), error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		err := report.run(ctx, p, entries, summarize)
		return func() { d.flips = report }, err
	})
}

func (vm *viewModel) flipRows() []formRow {
	d := &vm.desk.deals
	r := []formRow{heading("Buy and improve"), hint("Up to 8 low-cost bases. Compare one or two steps. The first step in a pair must guarantee its modifier. Every step keeps existing modifiers. Verified roll tables, representative tier values and at least 3 independent close sellers per priced result."), hint("Compare low asking prices with purchase plus materials. Unpriced rolls count as zero. A resale is never guaranteed.")}
	s := d.flips
	if s == nil || s.source != vm.candidateSource() {
		return append(r, hint("Choose Find profitable crafts to check these offers and material costs."))
	}
	budget, e := readAmount(d.budget)
	minimum, e2 := readAmount(d.minimum)
	if e != nil || e2 != nil || budget != s.budget || minimum != s.minimum {
		return append(r, warning("Budget or minimum changed. Run the craft scan again."))
	}
	r = append(r, fact("Bases checked", count(s.checked)), fact("Affordable crafts compared", count(s.actions)), fact("Two-step routes included", count(s.chains)), fact("Too few priced rolls", count(s.unsupported)), fact("Unavailable or over budget", count(s.excluded)))
	if s.limited > 0 {
		r = append(r, hint("Search limit reached. Some offers or large roll tables were skipped."))
	}
	if len(s.picks) == 0 {
		return append(r, hint("No craft cleared the minimum with 80% of rolls priced and at least a 50% chance of beating total cost. Try a complete advanced copy with an asking price."))
	}
	rows, picks, signals := vm.profitRanks(s)
	r = append(r, rows...)
	for _, x := range picks {
		r = append(r, heading(x.item.name), fact("Estimated margin", vm.targetCost(x.margin)), fact("1 · Buy", vm.targetCost(x.item.cost)))
		r = append(r, vm.profitDetails(x, signals[x.strategy()])...)
		r = append(r, costSteps(x, 2, vm.targetCost)...)
		r = append(r, fact("Total at risk", vm.targetCost(x.item.cost+x.cost)), fact("Weighted low asks", vm.targetCost(x.value)), fact("Rolls beating cost and resale as-is", targetChance(min(1, x.chance))), fact("Price coverage", targetChance(min(1, x.coverage))), fact("Minimum close sellers", count(x.near)))
		if x.unchanged > 0 {
			r = append(r, fact("Low estimate before crafting", vm.targetCost(x.unchanged)))
		} else {
			r = append(r, hint("No independent price for the unchanged base. Compare selling it as-is before spending."))
		}
		if x.example != "" {
			r = append(r, hint("Example winning roll · "+x.example))
		}
		r = append(r, buttons(button("Explore this base", func() { vm.changePage("Recreate"); vm.recreateFrom(&x.item) })))
		if x.item.item != nil && !vm.desk.noHistory && vm.sessions.store.Dir != "" {
			r = append(r, buttons(button("Record purchase…", func() { vm.openPurchase(x) })))
		}
	}
	return r
}
