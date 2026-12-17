package craft

import (
	"context"
	"testing"
)

func TestPlannedExample(t *testing.T) {
	p, err := NewTargetPlanner(t.Context(), Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Add: []Goal{{ID: "prefix|+# to maximum Energy Shield"}, {ID: "suffix|+#% to Fire Resistance"}}}
	result, err := p.SolveGoals(t.Context(), g)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range result.Routes {
		if len(r.Steps) < 2 || !r.Known || r.Estimated || r.Loss > 0 {
			continue
		}
		ex, err := p.Examples(t.Context(), g, r)
		if err != nil || ex.Hit == nil || ex.Hit.Paid > r.MaxCost || ex.Hit.Mean > ex.Hit.Paid || ex.Hit.Probability <= 0 || ex.Hit.Probability > 1 {
			t.Fatalf("missing example %+v %v %v", ex, err, r.Steps)
		}
		if ex.Miss == nil {
			t.Fatal("missing miss")
		}
		next, e := p.ForItem(t.Context(), ex.Hit.Item)
		if e != nil {
			t.Fatal(e)
		}
		res, e := next.SolveGoals(t.Context(), g)
		if e != nil || !res.Complete {
			t.Fatal("goals not met", res.Message, e)
		}
		r.Estimated = true
		if bad, _ := p.Examples(t.Context(), g, r); bad.Hit != nil {
			t.Fatal("estimated route ranked")
		}
		return
	}
	t.Fatal("missing route", result.Message)
}
