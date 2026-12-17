package craft

import (
	"cmp"
	"context"
	"math"
	"math/bits"
	"slices"

	"pricerth/internal/parser"
)

// RouteExample represents a specific sequence of tiers at representative
// values. Its probability is deliberately separate from a policy's total
// chance, which can include many different end items and other paths.
type RouteExample struct {
	Item                    *parser.Item
	Steps                   []string
	Probability, Paid, Mean float64
}
type RouteExamples struct {
	Hit, Miss *RouteExample
	Limited   bool
}

// Examples replays a bounded selection of legal outcomes using the
// selected supplies. A player following the example stops on any other
// result. Rebuilding the catalogue after each step rechecks exclusivity,
// rarity and the actual Keep rolls on the changed item.
func (p *TargetPlanner) Examples(ctx context.Context, g GoalSet, r TargetRoute) (RouteExamples, error) {
	var out RouteExamples
	n := len(r.Steps)
	if !r.Known || r.Estimated || r.Loss > 0 || n < 2 || n != len(r.Supplies) || n != len(r.Forecast) || n != len(r.StepCosts) || r.MaxCost <= 0 {
		return out, nil
	}
	set, _, _, problem := p.requirements(g)
	if problem != "" {
		return out, nil
	}
	for id, text := range g.LockedRolls {
		if text != "" && p.mods[id].CurrentText != text {
			return out, nil
		}
	}
	type option struct {
		a            CraftAction
		index, score int
		prob         float64
	}
	visited := 0
	var visit func(*TargetPlanner, int, RouteExample) error
	visit = func(cur *TargetPlanner, i int, prior RouteExample) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if visited >= 12 || len(prior.Steps) >= 8 {
			out.Limited = true
			return nil
		}
		visited++
		acts, err := cur.Actions(ctx, g.Keep)
		if err != nil {
			return err
		}
		placed := set.placements(cur.it.Mods)
		before := set.item(cur.it.Rarity, cur.it.Mods)
		var opts []option
		for _, a := range acts {
			if supply(a.Step) != r.Supplies[i] || a.Offers != 1 || a.Evidence != "Verified" || !a.Known || a.Cost <= 0 || math.Abs(a.Cost-r.StepCosts[i]) > 1e-8 || prior.Paid+a.Cost > r.MaxCost+eps {
				continue
			}
			for j, o := range a.Outcomes {
				if !(o.P > 0 && o.P <= 1) {
					continue
				}
				mask := set.after(placed, o)
				if before.mask&set.all&^mask != 0 {
					continue
				}
				gain := bits.OnesCount(mask & set.all &^ before.mask)
				if mask == set.all && set.fitsAfter(cur.it.Mods, o, a.Step) {
					gain = 99
				}
				opts = append(opts, option{a, j, gain, o.P})
			}
		}
		slices.SortStableFunc(opts, func(a, b option) int {
			if a.score != b.score {
				return cmp.Compare(b.score, a.score)
			}
			return cmp.Compare(b.prob, a.prob)
		})
		example := func(x option) *RouteExample {
			it, err := cur.Preview(x.a, x.index)
			if err != nil {
				return nil
			}
			return &RouteExample{Item: it, Steps: append(slices.Clone(prior.Steps), x.a.Name+" · "+cur.OutcomeLabel(x.a, x.index)), Probability: prior.Probability * x.prob, Paid: prior.Paid + x.a.Cost, Mean: prior.Mean + prior.Probability*x.a.Cost}
		}
		for _, x := range opts {
			if x.score == 0 && out.Miss == nil {
				out.Miss = example(x)
				if out.Miss != nil {
					break
				}
			}
		}
		for _, x := range opts[:min(4, len(opts))] {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if x.score != 99 && len(r.Forecast[i].Branches) == 0 {
				continue
			}
			ex := example(x)
			if ex == nil {
				continue
			}
			if x.score == 99 {
				out.Hit = ex
				return nil
			}
			if visited >= 12 {
				out.Limited = true
				break
			}
			next, err := cur.ForItem(ctx, ex.Item)
			if err != nil {
				continue
			}
			for _, b := range r.Forecast[i].Branches {
				if b.Next > i+1 && b.Next <= n && b.Probability > 0 {
					if err := visit(next, b.Next-1, *ex); err != nil {
						return err
					}
					if out.Hit != nil {
						return nil
					}
				}
			}
		}
		return nil
	}
	err := visit(p, 0, RouteExample{Probability: 1})
	return out, err
}
