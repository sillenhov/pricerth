package craft

import (
	"cmp"
	"context"
	"slices"
)

// Saving compares one explicit tier relaxation with today's cheapest safe
// completion. Neither the old nor new figure assumes a free replacement base.
type Saving struct {
	Changes            []Goal
	ID                 string
	Before, After      int
	Goals              GoalSet
	Route              TargetRoute
	Average, Reduction float64
	BaselineKnown      bool
}

func (p *TargetPlanner) Savings(ctx context.Context, g GoalSet, e Economics) ([]Saving, error) {
	return p.compareSavings(ctx, g, e, false)
}

// Compromises explores single changes first and pairs only if a one-step
// relaxation does not unlock a route or reduce the average by a quarter.
func (p *TargetPlanner) Compromises(ctx context.Context, g GoalSet, e Economics) ([]Saving, error) {
	return p.compareSavings(ctx, g, e, true)
}
func (p *TargetPlanner) compareSavings(ctx context.Context, g GoalSet, e Economics, deeper bool) ([]Saving, error) {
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
	var singles []int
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
		singles = append(singles, i)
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
		s := Saving{Changes: []Goal{alt.Add[i]}, ID: goal.ID, Before: goal.Tier, After: next, Goals: alt, Route: plan.Route, Average: plan.Risk.Average, BaselineKnown: have}
		if have {
			s.Reduction = current.Risk.Average - plan.Risk.Average
		}
		savings = append(savings, s)
	}
	if deeper && !slices.ContainsFunc(savings, func(s Saving) bool { return !have || s.Average <= .75*current.Risk.Average }) {
		lower := func(a *Goal) bool {
			t := 0
			for _, n := range p.mods[a.ID].Tiers {
				if n > a.Tier && (t == 0 || n < t) {
					t = n
				}
			}
			if t == 0 {
				return false
			}
			a.Tier = t
			return true
		}
		for ix, i := range singles {
			for _, j := range singles[ix:] {
				alt := g
				alt.Add = slices.Clone(g.Add)
				if !lower(&alt.Add[i]) || !lower(&alt.Add[j]) {
					continue
				}
				plan, ok, err := best(alt)
				if err != nil {
					return nil, err
				}
				if !ok || have && plan.Risk.Average > .75*current.Risk.Average {
					continue
				}
				changes := []Goal{alt.Add[i]}
				if i != j {
					changes = append(changes, alt.Add[j])
				}
				s := Saving{Changes: changes, ID: g.Add[i].ID, Before: g.Add[i].Tier, After: alt.Add[i].Tier, Goals: alt, Route: plan.Route, Average: plan.Risk.Average, BaselineKnown: have}
				if have {
					s.Reduction = current.Risk.Average - s.Average
				}
				savings = append(savings, s)
			}
		}
	}
	slices.SortStableFunc(savings, func(a, b Saving) int { return cmp.Compare(a.Average, b.Average) })
	return savings, nil
}
