package craft

import (
	"context"
	"errors"
	"math"
	"testing"
)

func trialBranches() TargetRoute {
	return TargetRoute{
		Known: true, Chance: .43, Loss: .185, Cost: 3.4, MaxCost: 9,
		Steps: []string{"Start", "Cheap", "Expensive"}, StepCosts: []float64{1, 2, 8},
		Forecast: []StepForecast{
			{Finish: .15, Loss: .1, Success: .43, Branches: []RollBranch{{Probability: .2, Next: 2}, {Probability: .25, Next: 3}}},
			{Finish: .4, Loss: .3, Success: .4},
			{Finish: .8, Loss: .1, Success: .8},
		},
	}
}

func TestTrialsWeightedBranches(t *testing.T) {
	r := trialBranches()
	res := TargetResult{Routes: []TargetRoute{r}}
	e := Economics{Initial: 2, Budget: 11}
	s, err := res.SimulateRoute(context.Background(), r, e, 1, 71)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(float64(s.Successes)/TrialCount-r.Chance) > .02 || math.Abs(float64(s.Lost)/TrialCount-r.Loss) > .02 ||
		s.Misses+s.Lost+s.Successes != TrialCount || s.MeanCopies != 1 || math.Abs(s.MeanSteps-1.45) > .03 {
		t.Fatal("terminal outcomes", s)
	}
	if math.Abs(s.All.Mean-(r.Cost+e.Initial)) > .15 || s.All.Median != 3 || s.All.P90 != 11 || s.All.Peak != 11 || s.Finished.P90 != 11 {
		t.Fatal("charged a sibling branch or omitted failed attempts", s)
	}
	if same, err := res.SimulateRoute(context.Background(), r, e, 1, 71); err != nil || same != s {
		t.Fatal("seed did not replay", err)
	}
	if lo, hi := s.Interval(); lo >= float64(s.Successes)/TrialCount || hi <= float64(s.Successes)/TrialCount {
		t.Fatal(lo, hi)
	}
	if _, hi := (TrialResult{}).Interval(); hi <= 0 {
		t.Fatal("zero hits claimed impossible")
	}
	if lo, _ := (TrialResult{Successes: TrialCount}).Interval(); lo >= 1 {
		t.Fatal("sample claimed certainty")
	}
}

func TestTrialsCashAndLoss(t *testing.T) {
	// First miss leaves just enough for a replacement and the whole second
	// branch. Salvage on a replaced item does not pay for a third copy.
	r := TargetRoute{Known: true, Chance: .4, Cost: 2.6, MaxCost: 5, Steps: []string{"Start", "Complete"}, StepCosts: []float64{1, 4},
		Forecast: []StepForecast{{Success: .4, Branches: []RollBranch{{Probability: .4, Next: 2}}}, {Finish: 1, Success: 1}}}
	e := Economics{Budget: 7.5, Initial: .5, Replacement: 1, ReplacementKnown: true, Salvage: 1}
	ctx := context.Background()
	res := TargetResult{Routes: []TargetRoute{r}}
	s, err := res.SimulateRoute(ctx, r, e, 100, 34)
	if err != nil || math.Abs(float64(s.Successes)/TrialCount-.64) > .02 || math.Abs(s.MeanCopies-1.6) > .02 ||
		math.Abs(s.MeanCredit-.6) > .02 || math.Abs(s.All.Mean-5.26) > .1 || s.BudgetStops+s.Successes != TrialCount ||
		s.All.Peak != 7.5 || r.Risk(e).WithinBudget != .4 {
		t.Fatal("failed copies or reserve", s, err)
	}
	e.Budget = 0
	if capped, err := res.SimulateRoute(ctx, r, e, 2, 34); err != nil || capped.Capped != s.BudgetStops || capped.All != s.All {
		t.Fatal("copy cap", err, capped)
	}
	r.Loss, r.Forecast[0].Loss = .6, .6
	r.Estimated = true
	stopped, err := res.SimulateRoute(ctx, r, e, 10, 89)
	if err != nil || stopped.MeanCopies != 1 || stopped.Lost+stopped.Successes != TrialCount || stopped.MeanCredit != 0 || stopped.Lost == 0 || !stopped.Estimated {
		t.Fatal("retried after losing a tier or promoted estimate", stopped, err)
	}
}

func TestTrialsRejectMissingEvidence(t *testing.T) {
	ctx := context.Background()
	for _, mutate := range []func(*TargetRoute){
		func(r *TargetRoute) { r.Known = false }, func(r *TargetRoute) { r.StepCosts = nil },
		func(r *TargetRoute) { r.Forecast[0].Branches[1].Next = 1 }, func(r *TargetRoute) { r.Forecast[0].Branches[0].Probability = -.1 },
		func(r *TargetRoute) { r.Forecast[0].Finish = .8 }, func(r *TargetRoute) { r.Forecast[1].Success = .8 },
		func(r *TargetRoute) { r.Loss = .9 }, func(r *TargetRoute) { r.StepCosts[2] = math.NaN() },
		func(r *TargetRoute) { r.MaxCost = 3 }, func(r *TargetRoute) { r.Cost = 1 },
	} {
		r := trialBranches()
		mutate(&r)
		if _, err := (TargetResult{}).SimulateRoute(ctx, r, Economics{}, 1, 1); err == nil {
			t.Fatal("accepted inconsistent forecast", r)
		}
	}
	r := trialBranches()
	for _, c := range []struct {
		res    TargetResult
		e      Economics
		copies int
	}{
		{TargetResult{Partial: true}, Economics{}, 1}, {TargetResult{}, Economics{Budget: 9, Initial: 1}, 1},
		{TargetResult{}, Economics{}, 2}, {TargetResult{}, Economics{ReplacementKnown: true, Salvage: 1}, 2},
		{TargetResult{}, Economics{ReplacementKnown: true}, 101},
	} {
		if _, err := c.res.SimulateRoute(ctx, r, c.e, c.copies, 1); err == nil {
			t.Fatal("accepted invalid simulation", c)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := (TargetResult{}).SimulateRoute(cancelled, r, Economics{}, 1, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTrialsRecoveryPolicy(t *testing.T) {
	r := retrySearch{trace: true, budget: 3, steps: 2, cells: 3, states: []retryNode{
		{done: true, moves: []retryMove{{name: "Setup", cost: 1, units: 1, hit: .05, edges: []retryEdge{{id: 1, p: .6}, {id: 2, p: .25}}}}},
		{done: true, moves: []retryMove{{name: "Too expensive", cost: 3, units: 3, hit: 1}, {name: "A", cost: 2, units: 2, hit: .5}}},
		{done: true, moves: []retryMove{{name: "B", cost: 1, units: 1, hit: .8}}},
	}}
	var out RetryPlan
	if err := r.evaluate(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	a := out.Ordinary
	s := a.Trials
	if s == nil || math.Abs(s.All.Mean-a.Average) > .04 || s.All.Peak != a.Reserve || s.All.P90 != 3 || math.Abs(float64(s.Successes)/TrialCount-a.Chance) > .02 || math.Abs(s.MeanSteps-1.85) > .02 {
		t.Fatal("ignored adaptive follow-up", s, a)
	}
	r = retrySearch{trace: true, budget: 2, steps: 6, cells: 2, states: []retryNode{
		{done: true, moves: []retryMove{{name: "Reroll", cost: 1, units: 1, hit: .2, edges: []retryEdge{{id: 0, p: .8}}}}},
	}}
	if err := r.evaluate(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	s = out.Ordinary.Trials
	if s.All.Peak != 2 || math.Abs(s.MeanSteps-1.8) > .02 || math.Abs(float64(s.Successes)/TrialCount-.36) > .02 {
		t.Fatal("loop exceeded remaining budget", s)
	}
}

func TestTrialsPlannerAgreement(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Add: []Goal{{"suffix|+#% to Fire Resistance", 2}}}
	for _, m := range p.Mods() {
		if m.Current && m.Side == "prefix" {
			g.Add = append(g.Add, Goal{m.ID, m.CurrentTier})
		}
	}
	res, err := p.SolveGoals(ctx, g)
	if err != nil || res.Partial || len(res.Routes) == 0 {
		t.Fatal(res.Message, err)
	}
	var safe, risky bool
	for _, r := range res.Routes {
		s, err := res.SimulateRoute(ctx, r, Economics{}, 1, 44)
		if err != nil {
			t.Fatal(r.Steps, err)
		}
		if r.Loss > 0 {
			risky = true
		}
		if r.Safe() {
			safe = true
			if s.Lost != 0 {
				t.Fatal("safe route lost a matched tier", r.Steps)
			}
		}
	}
	if !safe || !risky {
		t.Fatal("missing safe or risky comparison", safe, risky)
	}
}
