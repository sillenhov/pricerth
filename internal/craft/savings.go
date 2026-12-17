package craft

import (
	"cmp"
	"context"
	"slices"
)

// Saving compares one explicit tier relaxation with today's cheapest safe
// completion. Neither the old nor new figure assumes a free replacement base.
type Saving struct {
	ID                 string
	Before, After      int
	Goals              GoalSet
	Route              TargetRoute
	Average, Reduction float64
	BaselineKnown      bool
}

func (p *TargetPlanner) Savings(ctx context.Context, g GoalSet, e Economics) ([]Saving, error) {
	best := func(g GoalSet) (CraftPolicy, bool, error) {
		if err := ctx.Err(); err != nil {
			return CraftPolicy{}, false, err
		}
		r, err := p.SolveGoals(ctx, g)
		if err != nil {
			return CraftPolicy{}, false, err
		}
		if r.Complete {
			return CraftPolicy{Risk: RiskSummary{Known: true, Average: e.Initial}, Route: TargetRoute{Known: true, Chance: 1}}, true, nil
		}
		var winner CraftPolicy
		ok := false
		for _, policy := range r.Policies(Safe, e) {
			if !ok || policy.Risk.Average < winner.Risk.Average {
				winner = policy
				ok = true
			}
		}
		return winner, ok, nil
	}
	current, have, err := best(g)
	if err != nil {
		return nil, err
	}
	var savings []Saving
	for i, goal := range g.Add {
		if goal.Tier <= 0 {
			continue
		}
		next := 0
		for _, tier := range p.mods[goal.ID].Tiers {
			if tier > goal.Tier && (next == 0 || tier < next) {
				next = tier
			}
		}
		if next == 0 {
			continue
		}
		alt := g
		alt.Add = slices.Clone(g.Add)
		alt.Add[i].Tier = next
		plan, ok, err := best(alt)
		if err != nil {
			return nil, err
		}
		if !ok || have && plan.Risk.Average >= current.Risk.Average-eps {
			continue
		}
		s := Saving{ID: goal.ID, Before: goal.Tier, After: next, Goals: alt, Route: plan.Route, Average: plan.Risk.Average, BaselineKnown: have}
		if have {
			s.Reduction = current.Risk.Average - plan.Risk.Average
		}
		savings = append(savings, s)
	}
	slices.SortStableFunc(savings, func(a, b Saving) int { return cmp.Compare(a.Average, b.Average) })
	return savings, nil
}
