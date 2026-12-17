package craft

import (
	"cmp"
	"context"
	"math"
	"slices"
)

type Objective string

const (
	Safe      Objective = "Safe"
	Cheapest  Objective = "Cheapest"
	Fastest   Objective = "Fastest"
	Budget    Objective = "Budget"
	Profit    Objective = "Profit"
	Potential Objective = "Maximum potential"
)

// Economics describes an independent attempt. The first base may already
// be owned. A replacement price is required for subsequent attempts.
// Salvage is an expected credit, never treated as cash available in advance.
type Economics struct {
	Budget, Initial, Replacement, Salvage, Finished float64
	ReplacementKnown, FinishedKnown                 bool
}

type RiskSummary struct {
	Known, AllCostsKnown, ProfitKnown, BudgetSet, Conservative  bool
	Average, Median, P90, WithinBudget, Profit, ExpectedActions float64
}

type CraftPolicy struct {
	Route    TargetRoute
	Risk     RiskSummary
	Verified bool
}

func (r TargetRoute) Safe() bool { return r.Known && !r.Estimated && r.Loss == 0 && r.Chance > 0 }

// Risk uses the full branch reserve on every try for budget guarantees.
// These are upper bounds for variable cost paths. Mean spend, in contrast,
// uses the probability of reaching each paid step, including early stops.
func (r TargetRoute) Risk(e Economics) RiskSummary {
	p := r.Chance
	if !r.Known || !finite(p) || p <= 0 || p > 1 || r.Cost < 0 || r.MaxCost < r.Cost-eps {
		return RiskSummary{}
	}
	for _, v := range []float64{e.Budget, e.Initial, e.Replacement, e.Salvage, e.Finished, r.Cost, r.MaxCost} {
		if !finite(v) || v < 0 {
			return RiskSummary{}
		}
	}
	a := r.MeanActions
	if a == 0 {
		a = float64(r.Depth)
	}
	s := RiskSummary{Known: true, AllCostsKnown: e.ReplacementKnown || p == 1, BudgetSet: e.Budget > 0, ExpectedActions: a / p, Conservative: r.MaxCost > r.Cost+eps}
	// E[failures before first success] = (1-p)/p.
	s.Average = e.Initial + r.Cost/p
	if s.AllCostsKnown {
		s.Average += (e.Replacement - e.Salvage) * ((1 - p) / p)
	}
	s.ProfitKnown = s.AllCostsKnown && e.FinishedKnown
	if s.ProfitKnown {
		s.Profit = e.Finished - s.Average
	}
	first := e.Initial + r.MaxCost
	repeat := r.MaxCost
	if e.ReplacementKnown {
		repeat += e.Replacement
	}
	reserve := func(q float64) float64 {
		if p >= q {
			return first
		}
		return first + (math.Ceil(math.Log1p(-q)/math.Log1p(-p)-1e-12)-1)*repeat
	}
	s.Median, s.P90 = reserve(.5), reserve(.9)
	if s.BudgetSet && e.Budget+eps >= first {
		s.WithinBudget = p
		if e.ReplacementKnown && p < 1 {
			if repeat == 0 {
				s.WithinBudget = 1
			} else {
				n := 1 + math.Floor((e.Budget-first+eps)/repeat)
				s.WithinBudget = -math.Expm1(n * math.Log1p(-p))
			}
		}
	}
	if !finite(s.Average) || !finite(s.P90) || !finite(s.ExpectedActions) {
		return RiskSummary{}
	}
	return s
}

// Policies compares only complete plans. Hard locks are enforced while
// generating candidates. Explicit objectives can compare estimated rolls.
func (t TargetResult) Policies(objective Objective, e Economics) []CraftPolicy {
	if t.Partial {
		return nil
	}
	var result []CraftPolicy
	for _, r := range t.Routes {
		s := r.Risk(e)
		if !s.Known || s.BudgetSet && s.WithinBudget <= 0 || objective == Safe && !r.Safe() || objective == Profit && !s.ProfitKnown {
			continue
		}
		result = append(result, CraftPolicy{r, s, r.Safe()})
	}
	slices.SortStableFunc(result, func(a, b CraftPolicy) int {
		var d int
		switch objective {
		case Cheapest:
			d = cmp.Compare(a.Risk.Average, b.Risk.Average)
		case Fastest:
			d = cmp.Compare(a.Risk.ExpectedActions, b.Risk.ExpectedActions)
		case Profit:
			d = cmp.Compare(b.Risk.Profit, a.Risk.Profit)
		case Potential:
			d = cmp.Compare(b.Route.Chance, a.Route.Chance)
		default:
			if e.Budget > 0 {
				d = cmp.Compare(b.Risk.WithinBudget, a.Risk.WithinBudget)
			} else {
				d = cmp.Compare(b.Route.Chance, a.Route.Chance)
			}
		}
		if d != 0 {
			return d
		}
		return cmp.Compare(a.Risk.Average, b.Risk.Average)
	})
	return result
}

// GoalSet is shared by the planner, saved projects and offline replay.
type GoalSet struct {
	LockedRolls  map[string]string
	Keep, Remove []string
	Add          []Goal
	Rules        Constraints
}

// Constraints describe the finished item. Minimum applies to the first
// numeric stat of a selected modifier. Any requires one listed modifier.
type Constraints struct {
	Minimum                    map[string]float64
	Any                        []Goal
	Avoid                      []string
	Prefer                     []Goal
	FreePrefixes, FreeSuffixes int
}

func (p *TargetPlanner) SolveGoals(ctx context.Context, g GoalSet) (TargetResult, error) {
	return p.solveFlexible(ctx, g)
}

// WithBudget shares the immutable catalogue. Each invocation gets private
// transition and quote caches so cancelling an earlier run is safe.
func (p *TargetPlanner) WithBudget(budget float64) *TargetPlanner {
	if budget == p.in.BudgetDivine {
		return p
	}
	q := TargetPlanner{in: p.in, it: p.it, choices: p.choices, pools: p.pools, mods: p.mods, requiredGroups: p.requiredGroups}
	q.in.BudgetDivine = budget
	q.lock = make(chan struct{}, 1)
	q.next = make(map[transition]*targetState)
	q.quotes = make(map[string]Use)
	return &q
}
