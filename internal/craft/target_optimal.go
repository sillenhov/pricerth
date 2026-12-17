package craft

import (
	"cmp"
	"context"
	"math"
	"slices"
)

// A policy may prescribe different follow-ups for different first hits.
// No follow-up on an outcome means stop. The currency already spent on
// that outcome still contributes to the cost of the attempt.
type craftPolicy struct {
	actions                     float64
	move                        *craftMove
	branches                    []chosenArm
	known, assumed              bool
	chance, cost, maxCost, loss float64
	depth                       int
}
type chosenArm struct {
	arm    *craftArm
	policy *craftPolicy
}

// For a candidate price per success v, maximize v*P(success) - E[spend].
// A continuation with negative value is worse than stopping. At the
// optimum the root's maximum is zero. Updating v to E[spend]/P(success)
// converges over the finite set of policies (fractional programming).
// The first pass maximizes chance to get an upper bound, and doubles
// as the fallback when no complete route can be priced.
type craftObjective struct {
	value                  float64
	budget                 float64
	priced, safe, verified bool
}

func (o craftObjective) utility(p *craftPolicy) float64 {
	if o.value == 0 {
		return p.chance
	}
	return p.chance*o.value - p.cost
}
func (o craftObjective) better(a, b *craftPolicy) bool {
	if b == nil {
		return true
	}
	if d := cmp.Compare(o.utility(a), o.utility(b)); d != 0 {
		return d > 0
	}
	if a.chance != b.chance {
		return a.chance > b.chance
	}
	if a.known != b.known {
		return a.known
	}
	if a.cost != b.cost {
		return a.cost < b.cost
	}
	if a.depth != b.depth {
		return a.depth < b.depth
	}
	return a.maxCost < b.maxCost
}

func (o craftObjective) pass(ctx context.Context, nodes []*craftNode) (*craftPolicy, error) {
	// At each node retain the best utility for every distinct affordable
	// upper spend. Without a cap only the single best policy is needed.
	best := make(map[*craftNode][]*craftPolicy, len(nodes))
	var winner *craftPolicy
	for _, n := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		winner = nil
		var candidates []*craftPolicy
		for _, m := range n.moves {
			if o.verified && m.assumed || o.priced && !m.known || o.safe && m.loss > 0 || o.budget > 0 && m.cost > o.budget+eps {
				continue
			}
			var thresholds []float64
			if o.budget > 0 {
				// Continuations are mutually exclusive. Their budgets combine
				// by maximum, so only their union of breakpoints can matter.
				thresholds = append(thresholds, 0)
				for _, a := range m.arms {
					for _, child := range best[a.next] {
						if child.maxCost+m.cost <= o.budget+eps {
							thresholds = append(thresholds, child.maxCost)
						}
					}
				}
				slices.Sort(thresholds)
				thresholds = slices.Compact(thresholds)
			} else {
				thresholds = []float64{math.Inf(1)}
			}
			for _, limit := range thresholds {
				p := craftPolicy{actions: 1, move: m, depth: 1, chance: m.hit, cost: m.cost, maxCost: m.cost, loss: m.loss, known: m.known, assumed: m.assumed}
				for i := range m.arms {
					a := &m.arms[i]
					options := best[a.next]
					j := len(options) - 1
					for j >= 0 && options[j].maxCost > limit {
						j--
					}
					if j < 0 || o.utility(options[j]) < 0 {
						continue
					}
					next := options[j]
					p.branches = append(p.branches, chosenArm{a, next})
					p.chance += a.p * next.chance
					p.actions += a.p * next.actions
					p.cost += a.p * next.cost
					p.loss += a.p * next.loss
					p.maxCost = max(p.maxCost, m.cost+next.maxCost)
					p.depth = max(p.depth, 1+next.depth)
					p.assumed = p.assumed || next.assumed
					p.known = p.known && next.known
				}
				if p.chance <= 0 {
					continue
				}
				p.chance = min(1, p.chance)
				if o.budget > 0 {
					candidates = append(candidates, &p)
				}
				if o.better(&p, winner) {
					winner = &p
				}
			}
		}
		if winner == nil {
			continue
		}
		if o.budget <= 0 {
			best[n] = []*craftPolicy{winner}
			continue
		}
		slices.SortStableFunc(candidates, func(a, b *craftPolicy) int { return cmp.Compare(a.maxCost, b.maxCost) })
		var frontier []*craftPolicy
		for _, p := range candidates {
			if len(frontier) > 0 {
				last := frontier[len(frontier)-1]
				if !o.better(p, last) {
					continue
				}
				if p.maxCost == last.maxCost {
					frontier = frontier[:len(frontier)-1]
				}
			}
			frontier = append(frontier, p)
		}
		best[n] = frontier
	}
	return winner, nil
}

// Compare a currency-efficient route with the best odds for a single
// copy of the starting item. Keep the same price and lock constraints.
func (g *craftGraph) optimize(ctx context.Context, safe bool) (cheap, likely *craftPolicy, err error) {
	o := craftObjective{budget: g.p.in.BudgetDivine, safe: safe, priced: true}
	likely, err = o.pass(ctx, g.order)
	if err != nil {
		return nil, nil, err
	}
	if likely == nil {
		o.priced = false
		likely, err = o.pass(ctx, g.order)
		return likely, likely, err
	}
	cheap = likely
	for {
		o.value = cheap.cost / cheap.chance
		if !finite(o.value) || o.value <= 0 {
			return cheap, likely, nil
		}
		next, err := o.pass(ctx, g.order)
		if err != nil {
			return nil, nil, err
		}
		if next == nil || next.cost/next.chance >= o.value*(1-1e-12) {
			return cheap, likely, nil
		}
		cheap = next
	}
}
