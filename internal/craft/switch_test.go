package craft

import (
	"context"
	"math"
	"strings"
	"testing"
)

func TestSwitchRevealCostOnReset(t *testing.T) {
	c := []offerCycle{{"first", "reset", 1, .2, 1, .6, .5}, {"second", "again", 3, .6, 3, .2, 1}}
	got, ok := switchReveals(t.Context(), c, "", 0, 1, 5, 3)
	if !ok || math.Abs(got.Chance-.38) > eps || got.Cost != 5 || !strings.Contains(got.Detail, "2.5 div") {
		t.Fatal(got)
	}
	if _, ok := switchReveals(t.Context(), c, "", 0, 1, 4, 3); ok {
		t.Fatal("over budget")
	}
}
func TestLargerMixAndFracture(t *testing.T) {
	p, err := NewTargetPlanner(t.Context(), Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	var g GoalSet
	for _, m := range p.it.Mods {
		if m.Desecrated {
			continue
		}
		id := targetID(m.Side, m.Text)
		if len(g.Remove) < 4 {
			g.Remove = append(g.Remove, id)
		} else {
			g.Keep = append(g.Keep, id)
		}
	}
	g.Add = []Goal{{ID: "prefix|+# to maximum Life"}, {ID: "suffix|+#% to Fire Resistance"}}
	set, _, _, msg := p.requirements(g)
	if msg != "" {
		t.Fatal(msg)
	}
	ad := advisor{ctx: t.Context(), in: p.in, costs: map[string]Use{}}
	opts := p.markStrategies(&ad, set)
	if len(opts) < 3 {
		t.Fatal(opts)
	}
	mix := opts[len(opts)-1]
	if !strings.Contains(mix.Detail, "reverse order") || !mix.OddsKnown || mix.Chance <= 0 || mix.Cost != 4 || len(mix.Steps) != 5 {
		t.Fatal(mix)
	}
	f, ok := p.fractureComparison(&ad, set)
	if !ok || f.Chance != .2 || f.Evidence != "Estimated" {
		t.Fatal(f)
	}
	p.in.BudgetDivine = .8
	if _, ok := p.fractureComparison(&ad, set); ok {
		t.Fatal("budget")
	}
}
