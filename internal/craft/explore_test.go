package craft

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestExploreTiara(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Keep: []string{"prefix|#% increased Energy Shield"}, Remove: []string{"suffix|+#% to Lightning Resistance"}, Add: []Goal{{"prefix|#% increased Energy Shield\n+# to maximum Life", 1}, {"prefix|+# to maximum Energy Shield", 1}}}
	for _, steps := range []int{4, 12} {
		plan, err := p.Explore(ctx, g, 10, steps)
		if err != nil || plan.Ordinary == nil || plan.Ordinary.Reserve > 10 || plan.Ordinary.Chance <= 0 || plan.Ordinary.Average > plan.Ordinary.Reserve+eps || plan.Bench != nil {
			t.Fatalf("%+v %v", plan, err)
		}
		t.Log(steps, plan.States, plan.Ordinary.Action, plan.Ordinary.Chance, plan.Ordinary.Reserve, plan.Limited)
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Explore(ctx, g, 2, 9); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
func TestExploreKnownGeometric(t *testing.T) {
	raw := strings.Split(itemText(t, "ring_skull_whorl.txt"), "{ Desecrated Suffix Modifier")[0]
	raw = strings.ReplaceAll(strings.ReplaceAll(raw, "{ Suffix Modifier", "{ Fractured Suffix Modifier"), "{ Prefix Modifier", "{ Fractured Prefix Modifier")
	raw += "{ Suffix Modifier \"of the Jaguar\" (Tier: 2) — Attribute }\n+28(28-30) to Dexterity\n--------\nFractured Item\n"
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: parse(t, raw), Engine: engine(t), CurrencyCost: func(_ context.Context, s string) (float64, bool) { return .5, s == "Chaos Orb" }})
	if err != nil {
		t.Fatal(err)
	}
	goal := Goal{ID: "suffix|+#% to Fire Resistance", Tier: 2}
	g := GoalSet{Add: []Goal{goal}}
	hit := 0.0
	for _, a := range p.choices {
		if a.step.Name == "Chaos Orb" && a.step.Omen == "" {
			for _, o := range a.outcomes {
				if m := o.Added; m != nil && targetID(m.Side, m.Text) == goal.ID && m.Tier > 0 && m.Tier <= goal.Tier {
					hit += o.P
				}
			}
		}
	}
	for _, n := range []int{1, 2, 6, 7, 37, 48, 96} {
		result, err := p.Explore(ctx, g, .5*float64(n), max(10, n))
		a := result.Ordinary
		want := 1 - math.Pow(1-hit, float64(n))
		if err != nil || a == nil || a.Action != "Chaos Orb" || math.Abs(a.Chance-want) > eps || math.Abs(a.Average-.5*want/hit) > eps || a.Reserve != .5*float64(n) {
			t.Fatalf("got %+v (%+v), want %g: %v", a, result, want, err)
		}
	}
	g.Keep = []string{"suffix|+# to Dexterity"}
	if ans, _ := p.Explore(ctx, g, 2, 8); ans.Ordinary != nil {
		t.Fatal("locked slot was lost")
	}
}

func TestExploreBenchSeparate(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(_ context.Context, s string) (float64, bool) { return .5, s == "Incurable Hide" }})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{}
	for _, m := range p.Mods() {
		if m.Current {
			if m.Text == "+# to Dexterity" {
				g.Remove = append(g.Remove, m.ID)
			} else {
				g.Keep = append(g.Keep, m.ID)
			}
		}
	}
	plan, err := p.Explore(ctx, g, 1, 6)
	if err != nil || plan.Ordinary != nil || plan.Bench == nil || plan.Bench.Chance <= 0 || plan.Bench.Reserve != .5 {
		t.Fatalf("%+v %v", plan, err)
	}
	if low, _ := p.Explore(ctx, g, .1, 6); low.Bench != nil {
		t.Fatal("overspend")
	}
}

func TestExploreBranchReservesAndStop(t *testing.T) {
	r := retrySearch{budget: 3, steps: 2, cells: 3, states: []retryNode{
		{done: true, moves: []retryMove{{name: "Setup", cost: 1, units: 1, hit: .05, edges: []retryEdge{{id: 1, p: .6, label: "first"}, {id: 2, p: .25, label: "second"}}}}},
		{done: true, moves: []retryMove{{name: "Expensive", cost: 3, units: 3, hit: 1}, {name: "A", cost: 2, units: 2, hit: .5}}},
		{done: true, moves: []retryMove{{name: "B", cost: 1, units: 1, hit: .8}}},
	}}
	var out RetryPlan
	if err := r.evaluate(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	a := out.Ordinary
	if a == nil || math.Abs(a.Chance-.55) > eps || math.Abs(a.Average-2.45) > eps || a.Reserve != 3 || math.Abs(a.Stop-.1) > eps || len(a.Follow) != 2 || a.Follow[0].Action != "A" {
		t.Fatalf("%+v", a)
	}
}
