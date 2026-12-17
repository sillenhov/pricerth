package craft

import (
	"context"
	"math"
	"pricerth/internal/htc"
	"testing"
)

func TestAbyssOfferChanceConditionsOnRemoval(t *testing.T) {
	s := targetSet{goals: []Goal{{ID: "suffix|A", Tier: 1}, {ID: "prefix|X"}}, masks: map[string]uint{"suffix|A": 1, "prefix|X": 2}, want: 1, remove: 2, all: 3}
	mods := []htc.Placed{{Side: "prefix", Text: "X"}, {Side: "prefix", Text: "Y"}}
	hit := &htc.Roll{Side: "suffix", Text: "A", Tier: 1}
	miss := &htc.Roll{Side: "suffix", Text: "A", Tier: 2}
	a := CraftAction{Step: htc.Step{Currency: "desecrate"}, Offers: 3, Outcomes: []htc.Outcome{{Removed: 0, P: .25, Added: hit}, {Removed: 0, P: .25, Added: miss}, {Removed: 1, P: .5, Added: hit}}}
	if p := offerChance(s, mods, a); math.Abs(p-.5*(1-.125)) > eps {
		t.Fatal(p)
	}
	s.keep = map[string]bool{"prefix|Y": true}
	if p := offerChance(s, mods, a); p != 0 {
		t.Fatal("risk to locked affix", p)
	}
	s.keep = nil
	a.Outcomes = a.Outcomes[:2]
	if p := offerChance(s, mods, a); p != 0 {
		t.Fatal("partial distribution", p)
	}
}

func TestExploreLongRecoveryAndBudgetTrace(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Remove: []string{"suffix|+#% to Lightning Resistance"}, Add: []Goal{{"prefix|#% increased Energy Shield\n+# to maximum Life", 1}, {"prefix|+# to maximum Energy Shield", 1}}}
	plan, err := p.ExploreTrials(context.Background(), g, 7, 48)
	if err != nil || plan.Ordinary == nil || plan.Ordinary.Trials == nil || len(plan.Progress) < 2 || len(plan.Ordinary.Cases) == 0 || plan.Ordinary.Reserve > 7 || plan.Rounded {
		t.Fatal(err, plan)
	}
	var prev float64
	for _, pt := range plan.Progress {
		if pt.Chance+eps < prev || pt.Reserve > 7 {
			t.Fatal(pt)
		}
		prev = pt.Chance
	}
	t.Log("states", plan.States, "cases", len(plan.Ordinary.Cases), "chance", plan.Ordinary.Chance)
}
