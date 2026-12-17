package craft

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
)

// The checked Magic item supplies the actual prefix and suffix names.
// Both orders of the two new T1 hits must count.
func TestTargetLongTiara(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	keep := []string{"prefix|#% increased Energy Shield"}
	remove := []string{"suffix|+#% to Lightning Resistance"}
	add := []Goal{{"prefix|#% increased Energy Shield\n+# to maximum Life", 1}, {"prefix|+# to maximum Energy Shield", 1}}
	s, msg := p.selectWith(add, keep, remove)
	if msg != "" {
		t.Fatal(msg)
	}
	solve := func(budget float64) TargetResult {
		t.Helper()
		p.in.BudgetDivine = budget
		r := solveActions(t, p, add, keep, remove)
		if r.Partial || r.Complete {
			t.Fatalf("expected a full plan, got %q", r.Message)
		}
		for _, route := range r.Routes {
			checkForecast(t, route)
			if route.Loss != 0 || budget > 0 && route.MaxCost > budget {
				t.Errorf("risk %g, max %g, cap %g", route.Loss, route.MaxCost, budget)
			}
			for _, step := range route.Steps {
				if strings.Contains(step, "Annulment") && !strings.Contains(step, "Dextral Annulment") {
					t.Errorf("prefix at risk in %q", step)
				}
			}
			for i, choices := range route.Choices {
				for _, c := range choices {
					if c.When == "" || c.Next <= i+1 || c.Next > len(route.Steps) {
						t.Fatalf("unusable transition from step %d: %+v", i+1, c)
					}
				}
			}
		}
		return r
	}
	best := func(b float64) TargetRoute {
		t.Helper()
		r := solve(b)
		if len(r.Routes) == 0 {
			t.Fatalf("no route at %g: %q", b, r.Message)
		}
		return r.Routes[0]
	}
	if r := solve(2); len(r.Routes) != 0 || !strings.Contains(r.Message, "budget") {
		t.Fatal("two units cannot complete the plan safely")
	}
	two := best(3)
	if len(two.Steps) != 2 || !strings.Contains(two.Steps[1], "Dextral Erasure") || !strings.Contains(two.Steps[1], "Perfect Chaos Orb") {
		t.Fatalf("two-step route %v", two.Steps)
	}
	var regal, joint, chaos float64
	for _, a := range p.choices {
		if a.step.Name != "Perfect Regal Orb" {
			continue
		}
		for _, o := range a.outcomes {
			if o.Added == nil || s.match(targetID(o.Added.Side, o.Added.Text), o.Added.Tier)&s.want == 0 {
				continue
			}
			regal += o.P
			// Read a fresh distribution from the engine on this hypothetical
			// Rare. This path does not use the graph's conditioned pools.
			st, err := p.continuation(ctx, a.step, o, false)
			if err != nil || st == nil {
				t.Fatalf("lost base on upgrade: %v", err)
			}
			for _, b := range st.actions {
				exalt := b.step.Name == "Perfect Exalted Orb" && b.step.OmenName == "Omen of Sinistral Exaltation"
				replace := b.step.Name == "Perfect Chaos Orb" && b.step.OmenName == "Omen of Dextral Erasure"
				if !exalt && !replace {
					continue
				}
				placed := s.placements(st.mods)
				for _, z := range b.outcomes {
					got := s.after(placed, z)
					if exalt && got|s.remove == s.all {
						joint += o.P * z.P
					}
					if replace && got == s.all {
						chaos += o.P * z.P
					}
				}
			}
		}
	}
	if regal <= 0 || joint <= 0 || chaos <= 0 || math.Abs(two.Chance-chaos) > 1e-12 {
		t.Fatalf("engine probabilities %.8g, %.8g, %.8g vs %.8g", regal, joint, chaos, two.Chance)
	}
	three := best(5)
	if three.Depth != 3 || !slices.Equal(three.StepCosts, []float64{1, 2, 2}) || math.Abs(three.Chance-joint) > 1e-12 || math.Abs(three.Cost-(1+2*regal+2*joint)) > 1e-12 || three.MaxCost != 5 {
		t.Fatalf("wrong chance or conditional cost: %+v", three)
	}
	for i, needle := range []string{"either new T1 prefix", "Sinistral Exaltation", "+37% to Lightning Resistance"} {
		if !strings.Contains(three.Steps[i], needle) {
			t.Errorf("step %d missing %q in %q", i+1, needle, three.Steps[i])
		}
	}
	uncapped := solve(0)
	if len(uncapped.Routes) < 2 {
		t.Fatal("need both cost and likelihood comparisons")
	}
	first := uncapped.Routes[0]
	if first.Depth <= 3 || first.Cost/first.Chance >= three.Cost/three.Chance || !slices.ContainsFunc(uncapped.Routes, func(r TargetRoute) bool { return r.Chance > first.Chance }) {
		t.Errorf("missed a profitable Regal continuation or higher odds: %g / %g", first.Cost, first.Chance)
	}
	if !strings.Contains(strings.Join(first.Steps, " "), "Stop if Lightning Resistance is gone.") {
		t.Error("must stop before another annul when the first one succeeds")
	}
	// If a replacement is cheaper than an empty slot, a forced
	// suffix is a legal finish even though it isn't one of the goals.
	p.quotes = map[string]Use{}
	p.in.CurrencyCost = func(_ context.Context, name string) (float64, bool) {
		switch name {
		case "Perfect Essence of Thawing", "Omen of Dextral Crystallisation":
			return .125, true
		case "Perfect Exalted Orb":
			return .45, true
		case "Omen of Sinistral Exaltation":
			return .05, true
		}
		return 1, true
	}
	fixed := best(1.75)
	if len(fixed.Steps) != 3 || !strings.Contains(fixed.Steps[2], "Dextral Crystallisation") || !strings.Contains(fixed.Steps[2], "Perfect Essence of Thawing") || math.Abs(fixed.Chance-joint) > 1e-12 || math.Abs(fixed.Cost-(1+.5*regal+.25*joint)) > 1e-12 {
		t.Fatalf("missed cheaper guaranteed suffix replacement: %+v", fixed)
	}
	p.quotes = map[string]Use{}
	p.in.CurrencyCost = nil
	unknown := best(0)
	if unknown.Known || unknown.Cost != 0 || unknown.Chance <= first.Chance {
		t.Error("absent prices should retain highest odds without quoting free crafts")
	}
}

func TestTargetLongSixAffixes(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{Item: item(t, "ring_normal_sapphire.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	var add []Goal
	for _, m := range p.Mods() {
		switch m.Text {
		case "+# to Evasion Rating", "+# to maximum Life", "+# to maximum Mana", "+# to Strength", "+#% to Fire Resistance", "+#% to Cold Resistance":
			add = append(add, Goal{ID: m.ID})
		}
	}
	r := targetSolve(t, p, add...)
	if len(add) != 6 || len(r.Routes) == 0 || r.Partial {
		t.Fatalf("no complete plan for %d requested modifiers: %q", len(add), r.Message)
	}
	a := r.Routes[0]
	if a.Depth != 6 || len(a.Steps) < 6 || a.Chance <= 0 || a.Chance >= 1 || !a.Known || a.Cost >= a.MaxCost {
		t.Errorf("depth=%d, chance=%g, cost=%g / %g", a.Depth, a.Chance, a.Cost, a.MaxCost)
	}
}

func TestTargetLongOptimize(t *testing.T) {
	// Buying both continuations maximises chance. Buying only the cheap
	// one is better per success. A cap applies to each path, never a sum
	// over mutually exclusive branches.
	cheap := &craftNode{moves: []*craftMove{{known: true, hit: .5, cost: 1}}}
	costly := &craftNode{moves: []*craftMove{{known: true, hit: .1, cost: 20}}}
	root := &craftNode{moves: []*craftMove{{known: true, cost: 1, arms: []craftArm{{p: .5, next: cheap}, {p: .5, next: costly}}}}}
	g := craftGraph{p: &TargetPlanner{}, order: []*craftNode{cheap, costly, root}}
	g.p.in.BudgetDivine = 21
	best, high, err := g.optimize(context.Background(), false)
	if err != nil || best == nil || high == nil || best.cost != 1.5 || best.chance != .25 || best.maxCost != 2 || high.cost != 11.5 || high.chance != .3 || high.maxCost != 21 {
		t.Fatalf("wrong policies %+v / %+v (%v)", best, high, err)
	}
	g.p.in.BudgetDivine = 20
	_, high, err = g.optimize(context.Background(), false)
	if err != nil || high == nil || high.maxCost != 2 {
		t.Fatal("mean spend incorrectly substituted for the budget")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := g.optimize(ctx, false); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled search returned %v", err)
	}
}

// Verify the proposed last action against an independent engine reading
// after both requested prefixes have already landed.
func TestTargetTiaraEssenceFinish(t *testing.T) {
	raw := strings.Replace(itemText(t, "magic_tiara.txt"), "Magic\nUnassailable Ancestral Tiara of the Lightning", "Rare\nStorm Crown\nAncestral Tiara", 1)
	raw += `
{ Prefix Modifier "Dazzling" (Tier: 1) }
+65(61-73) to maximum Energy Shield
{ Prefix Modifier "Pope's" (Tier: 1) }
40(39-42)% increased Energy Shield
+45(42-49) to maximum Life
`
	e := engine(t)
	it, err := e.Read(parse(t, raw))
	if err != nil || it == nil || it.Craftable() != nil || len(it.Mods) != 4 {
		t.Fatalf("invalid Rare tiara: %v", err)
	}
	steps, err := e.Steps(it)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range steps {
		if step.Name != "Perfect Essence of Thawing" || step.OmenName != "Omen of Dextral Crystallisation" {
			continue
		}
		d, err := e.Outcomes(it, step)
		if err != nil || !d.Exclusive || len(d.Outcomes) != 1 {
			t.Fatalf("unexpected distribution: %v", err)
		}
		hit := d.Outcomes[0]
		if hit.P != 1 || hit.Removed != 1 || it.Mods[1].Text != "+#% to Lightning Resistance" || hit.Added == nil || hit.Added.Side != "suffix" || hit.Added.Text == it.Mods[1].Text {
			t.Fatalf("wrong replacement: %+v", hit)
		}
		return
	}
	t.Fatal("engine did not offer planned replacement")
}
