package craft

import (
	"context"
	"math/rand/v2"
)

// ExploreTrials runs the same policy search as Explore, retaining only the
// chosen moves long enough to sample spending. Copilot incurs no extra work.
func (p *TargetPlanner) ExploreTrials(ctx context.Context, goals GoalSet, budget float64, steps int) (RetryPlan, error) {
	plan, err := p.explore(ctx, goals, budget, steps, retryMode{trace: true})
	if err != nil {
		return plan, err
	}
	if ctx.Err() != nil {
		return plan, ctx.Err()
	}
	plan.Alternatives, err = p.offerStrategies(ctx, goals, plan.Budget, plan.Steps)
	return plan, err
}

// Indexed by actions left (minus one), item state and remaining budget
// units. Only expanded states need a row. A nil cell means stop.
type retryTrace [][][]*retryMove

func (t *retryTrace) remember(r *retrySearch, values []retryValue) {
	width := r.cells + 1
	layer := make([][]*retryMove, len(r.states))
	for i, n := range r.states {
		if !n.done {
			continue
		}
		for j, cell := range values[i*width : (i+1)*width] {
			if cell.move == nil {
				continue
			}
			if layer[i] == nil {
				layer[i] = make([]*retryMove, width)
			}
			layer[i][j] = cell.move
		}
	}
	*t = append(*t, layer)
}

func (t retryTrace) sample(ctx context.Context, r *retrySearch, first *retryMove, opt *RetryOption) error {
	if first == nil {
		return nil
	}
	v, err := runTrials(ctx, Economics{Budget: r.budget}, opt.Reserve, 1, 1, func(rng *rand.Rand) trialAttempt {
		var a trialAttempt
		left := r.cells
		m := first
		for turn := len(t); m != nil; turn-- {
			a.steps++
			a.cost += m.cost
			left -= m.units
			x := rng.Float64()
			if x < m.hit {
				a.won = true
				return a
			}
			if turn == 0 {
				break
			}
			x -= m.hit
			edges := m.edges
			m = nil
			for _, edge := range edges {
				if x < edge.p {
					if row := t[turn-1][edge.id]; row != nil {
						m = row[left]
					}
					break
				}
				x -= edge.p
			}
		}
		return a
	})
	if err != nil {
		return err
	}
	v.Estimated = first.bench
	opt.Trials = &v
	return nil
}
