package craft

import (
	"context"
	"fmt"
	"pricerth/internal/parser"
)

type offerCycle struct {
	name, reset                         string
	draw, hit, resetCost, miss, restore float64
}

// Only compare reveals available from the same state. A paid reset can
// fail to restore that state, in which case the attempt ends immediately.
func switchReveals(ctx context.Context, cycles []offerCycle, setup string, cost, reach, budget float64, steps int) (Strategy, bool) {
	var best Strategy
	for _, a := range cycles {
		for _, b := range cycles {
			if a.name == b.name || ctx.Err() != nil {
				continue
			}
			reserve, average, win, next := cost, cost, 0., reach
			for n := 1; 2*n < steps; n++ {
				reserve += a.draw + a.resetCost
				if !finite(reserve) || budget > 0 && reserve+b.draw > budget+eps {
					break
				}
				win += next * a.hit
				average += next * (a.draw + a.miss*a.resetCost)
				next *= a.miss * a.restore
				if next <= 0 {
					break
				}
				tail := offerLoop(steps-2*n, budget, reserve, next, b.draw, b.hit, b.resetCost, b.miss, b.restore)
				if tail.n == 0 || tail.win <= 0 || !finite(average+tail.average) {
					continue
				}
				chance := min(1., win+tail.win)
				if chance < best.Chance || chance == best.Chance && best.Cost <= tail.reserve {
					continue
				}
				var actions []string
				if setup != "" {
					actions = append(actions, setup)
				}
				actions = append(actions, fmt.Sprintf("First %d reveals · %s", n, a.name), a.reset, fmt.Sprintf("After the last reset switch to %s for up to %d more reveals.", b.name, tail.n))
				if tail.n > 1 {
					actions = append(actions, b.reset)
				}
				actions = append(actions, "Check every offer. Stop on success or any unexpected change. Only reset a recoverable miss with another reveal left.")
				best = Strategy{Title: fmt.Sprintf("Switch after %d · up to %d reveals", n, n+tail.n), Evidence: "Estimated", Known: true, OddsKnown: true, Cost: tail.reserve, Chance: chance, Steps: actions, Detail: fmt.Sprintf("Average spend %.4g div. Assumes independent offers. Repeat only after restoring the same item state. No final cleanup included.", average+tail.average-reserve)}
			}
		}
	}
	return best, best.Chance > 0
}
func (p *TargetPlanner) fractureComparison(ad *advisor, g targetSet) (Strategy, bool) {
	s := p.State()
	it := s.Item
	if it == nil || !it.Advanced || it.Rarity != parser.RarityRare || it.ItemLevel <= 0 || !equipment(it) || len(it.Dropped) > 0 || s.Fractured() || len(s.Pending) > 0 {
		return Strategy{}, false
	}
	if _, stop := itemGate(it); stop {
		return Strategy{}, false
	}
	_, _, _, eligible := markTargets(it)
	if eligible < 4 {
		return Strategy{}, false
	}
	hits := 0
	for _, m := range s.Affixes {
		if !m.Desecrated && !m.Fractured && m.Header > 0 && g.keep[targetID(m.Side, m.Text)] {
			hits++
		}
	}
	if hits == 0 || hits > eligible {
		return Strategy{}, false
	}
	u := ad.use("Fracturing Orb")
	if u.Known && p.in.BudgetDivine > 0 && u.Each > p.in.BudgetDivine+eps {
		return Strategy{}, false
	}
	return Strategy{Title: "Fracture a Keep roll · setup only", Evidence: "Estimated", Known: u.Known, Cost: u.Each, OddsKnown: true, Chance: float64(hits) / float64(eligible), Steps: []string{"Check the eligible modifiers before using a Fracturing Orb.", "Recheck the actual fracture. Stop if it locked the wrong modifier. Replan with the remaining slots."}, Detail: fmt.Sprintf("Chance to fracture any of %d Keep rolls among %d eligible modifiers under equal weights. This is permanent, blocks new marks and does not complete the other goals.", hits, eligible)}, true
}
