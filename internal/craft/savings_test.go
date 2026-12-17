package craft

import (
	"context"
	"errors"
	"testing"
)

func TestSavingsPreserveLocks(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Add: []Goal{{"prefix|+# to maximum Energy Shield", 1}}}
	options, err := p.Savings(ctx, g, Economics{})
	if err != nil || len(options) == 0 {
		t.Fatal(err, "no tier comparison")
	}
	for _, s := range options {
		if s.Goals.Keep[0] != g.Keep[0] || s.Goals.Add[0].Tier <= 1 || g.Add[0].Tier != 1 || s.Reduction <= 0 || s.Route.Loss > 0 || s.Route.Estimated {
			t.Fatalf("invalid tier change %+v", s)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Savings(ctx, g, Economics{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestBudgetDuringReplan(t *testing.T) {
	p := testRulesPool()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 60; i++ {
			_, _ = p.SolveGoals(context.Background(), GoalSet{Add: []Goal{{ID: "suffix|fire"}}})
		}
	}()
	for i := 1; i <= 200; i++ {
		if q := p.WithBudget(float64(i)); q.in.BudgetDivine != float64(i) || len(q.quotes) != 0 {
			t.Fatal("shared budget or quote cache")
		}
	}
	<-done
}
