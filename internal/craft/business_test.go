package craft

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestInvestmentAccounting(t *testing.T) {
	e := Economics{Initial: 3, ReplacementKnown: true, Replacement: 4, Salvage: 2, FinishedKnown: true, Finished: 15}
	for _, tc := range []struct {
		won, lost bool
		want      float64
	}{{true, false, 11}, {false, true, -4}, {false, false, -5}} {
		s, err := runTrials(t.Context(), e, 1, 2, 1, func(_ *rand.Rand) trialAttempt { return trialAttempt{cost: 1, won: tc.won, lost: tc.lost} })
		b := s.Business
		if err != nil || !b.Known || b.Capital != 9 || b.Mean != tc.want || b.P10 != tc.want || b.Worst != tc.want || tc.won && b.BreakEven != 4 || !tc.won && b.Losses != TrialCount {
			t.Fatal(s, err)
		}
	}
	e.Budget = 5
	s, err := runTrials(t.Context(), e, 1, 2, 1, func(_ *rand.Rand) trialAttempt { return trialAttempt{cost: 1} })
	if err != nil || s.Business.Mean != -2 || s.Business.Capital != 5 || s.BudgetStops != TrialCount {
		t.Fatal(s, err)
	}
}
func TestInvestmentProtected(t *testing.T) {
	r := TargetRoute{Known: true, Steps: []string{"Regal Orb"}, Chance: .5, Cost: 1, MaxCost: 1, StepCosts: []float64{1}, Forecast: []StepForecast{{Finish: .5, Success: .5}}}
	est := r
	est.Estimated = true
	result := TargetResult{Routes: []TargetRoute{r, est, trialBranches()}}
	plans, err := result.Investments(t.Context(), Economics{Finished: 4, FinishedKnown: true}, 1, 2)
	if err != nil || len(plans) != 1 || plans[0].Strategy != "Regal Orb" || math.Abs(plans[0].Trial.Business.Mean-1) > .1 {
		t.Fatal(plans, err)
	}
}
