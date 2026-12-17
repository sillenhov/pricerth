package craft

import (
	"context"
	"math"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func testRulesPool() *TargetPlanner {
	p := &TargetPlanner{
		in:   Inputs{Item: &parser.Item{Rarity: parser.RarityRare}, CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }},
		it:   &htc.Item{Rarity: "rare", MaxPrefixes: 3, MaxSuffixes: 3},
		mods: map[string]TargetMod{}, requiredGroups: map[string][]string{}, lock: make(chan struct{}, 1), quotes: map[string]Use{}, next: map[transition]*targetState{},
	}
	a := targetAction{step: exaltSteps[0]}
	for _, x := range []struct {
		text, side       string
		tier             int
		min, max, chance float64
	}{
		{"fire", "suffix", 1, 35, 40, .1}, {"fire", "suffix", 2, 25, 34, .2}, {"cold", "suffix", 2, 25, 34, .3}, {"life", "prefix", 1, 55, 60, .4},
	} {
		r := &htc.Roll{ModID: x.text, Side: x.side, Text: x.text, Tier: x.tier, Ranges: [][2]float64{{x.min, x.max}}, Groups: []string{x.text}}
		p.add(x.side, x.text, x.tier, r.Ranges, r.Groups, nil)
		a.outcomes = append(a.outcomes, htc.Outcome{Removed: -1, Added: r, P: x.chance})
	}
	p.choices = []targetAction{a}
	p.pools = []targetAction{a}
	return p
}

func flexible(t *testing.T, p *TargetPlanner, g GoalSet) TargetResult {
	t.Helper()
	r, err := p.SolveGoals(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFlexibleAnyAndMinimum(t *testing.T) {
	p := testRulesPool()
	fire, cold := Goal{ID: "suffix|fire"}, Goal{ID: "suffix|cold", Tier: 2}
	g := GoalSet{Rules: Constraints{Any: []Goal{fire, cold}, Minimum: map[string]float64{fire.ID: 30}}}
	r := flexible(t, p, g)
	if len(r.Routes) == 0 || math.Abs(r.Routes[0].Chance-.4) > eps || !strings.Contains(strings.Join(r.Routes[0].Notes, " "), "Partial tiers") {
		t.Fatal("must sum both alternatives while excluding partial tiers", r)
	}
	// Both alternatives roll on the same side. An omen with a restricted
	// denominator may change the probability but never the tier floor.
	for _, route := range r.Routes {
		if route.Depth != 1 || math.Abs(route.Chance-.4) > eps && math.Abs(route.Chance-2.0/3) > eps {
			t.Error("overlapping or missing hit", route)
		}
	}
	g.Rules.Any = nil
	g.Add = []Goal{fire}
	r = flexible(t, p, g)
	if len(r.Routes) == 0 || math.Abs(r.Routes[0].Chance-.1) > eps {
		t.Fatal("range floor", r)
	}
	g.Rules.Minimum[fire.ID] = 38
	if r := flexible(t, p, g); len(r.Routes) != 0 || r.Complete {
		t.Fatal("partial tier accepted", r)
	}
	g.Rules.Minimum[fire.ID] = math.NaN()
	if r := flexible(t, p, g); len(r.Routes) != 0 || r.Message == "" {
		t.Fatal("invalid floor", r)
	}
}

func TestFlexibleSlotsAndAvoid(t *testing.T) {
	p := testRulesPool()
	g := GoalSet{Rules: Constraints{FreeSuffixes: 3, Any: []Goal{{ID: "suffix|fire"}, {ID: "prefix|life"}}}}
	r := flexible(t, p, g)
	plain := false
	for _, route := range r.Routes {
		if route.Steps[0] == "Exalted Orb" && math.Abs(route.Chance-.4) < eps {
			plain = true
		}
	}
	if !plain {
		t.Fatal("reserved slots changed denominator", r)
	}
	g.Rules.FreePrefixes = 3
	if r := flexible(t, p, g); r.Complete || len(r.Routes) > 0 {
		t.Fatal("accepted final item with no available slot", r)
	}
	old := htc.Placed{ModID: "junk", Side: "suffix", Header: 1, Text: "junk", Lines: []string{"junk"}}
	p.it.Mods = []htc.Placed{old}
	p.add(old.Side, old.Text, 0, nil, nil, &old)
	a := p.choices[0]
	a.step = htc.Step{Currency: "chaos", Name: "Chaos Orb"}
	for i := range a.outcomes {
		a.outcomes[i].Removed = 0
	}
	p.choices = []targetAction{a}
	p.pools = nil
	g = GoalSet{Rules: Constraints{Avoid: []string{"suffix|junk", "suffix|cold"}}}
	r = flexible(t, p, g)
	if len(r.Routes) != 1 || math.Abs(r.Routes[0].Chance-.7) > eps {
		t.Fatal("must remove current and avoid a new unwanted family", r)
	}
	g.Rules.FreeSuffixes = 3
	r = flexible(t, p, g)
	if len(r.Routes) != 1 || math.Abs(r.Routes[0].Chance-.4) > eps {
		t.Fatal("replacement consumed a reserved slot", r)
	}
	g.Keep = []string{"suffix|junk"}
	if r := flexible(t, p, g); r.Complete || len(r.Routes) > 0 {
		t.Fatal("avoid silently overrode keep", r)
	}
	g.Rules = Constraints{}
	g.LockedRolls = map[string]string{"suffix|junk": "different"}
	if r := flexible(t, p, g); r.Complete || !strings.Contains(r.Message, "Keep") {
		t.Fatal("lost lock", r)
	}
}

func TestFlexiblePreferences(t *testing.T) {
	p := testRulesPool()
	g := GoalSet{Add: []Goal{{ID: "suffix|fire"}}, Rules: Constraints{Prefer: []Goal{{ID: "prefix|life"}}, FreePrefixes: 2}}
	r := flexible(t, p, g)
	var mandatory, optional bool
	for _, route := range r.Routes {
		if strings.Contains(strings.Join(route.Notes, " "), "Optional") {
			optional = true
		} else if route.Depth == 1 {
			mandatory = true
		}
	}
	if !mandatory || !optional {
		t.Fatalf("missing mandatory or optional routes %+v", r)
	}
	g.Rules.FreePrefixes = 3
	r = flexible(t, p, g)
	if len(r.Routes) == 0 || !strings.Contains(r.Message, "No complete route with the preference") {
		t.Fatal("preference overrode mandatory slots", r)
	}
}

func TestFlexibleBramble(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{
		Item: brambleItem(t), Engine: engine(t),
		CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	g := GoalSet{Rules: Constraints{FreeSuffixes: 1}}
	for _, m := range p.Mods() {
		if m.Current && m.Side == "prefix" {
			g.Keep = append(g.Keep, m.ID)
		}
	}
	r := flexible(t, p, g)
	if len(r.Routes) == 0 || r.Routes[0].Chance != 1 || !strings.Contains(r.Routes[0].Steps[0], "Dextral Annulment") {
		t.Fatal("opening a suffix must preserve all three prefixes", r)
	}
	g.Rules.FreePrefixes = 1
	if r := flexible(t, p, g); r.Complete || len(r.Routes) > 0 {
		t.Fatal("mandatory lock was displaced by an open slot", r)
	}
	g.Rules = Constraints{Any: []Goal{{ID: "suffix|+#% to Fire Resistance"}, {ID: "suffix|+#% to Cold Resistance"}}, FreeSuffixes: 1}
	r = flexible(t, p, g)
	if len(r.Routes) == 0 || r.Partial || len(r.Recovery)+len(r.Marks)+len(r.Strategies) > 0 {
		t.Fatal("missing full ordinary route", r)
	}
	for _, route := range r.Routes {
		if route.Depth < 2 || route.Loss != 0 || !strings.Contains(strings.Join(route.Steps, " "), "Annulment") {
			t.Fatalf("one-slot change must both add resistance and open a suffix %+v", route)
		}
	}
}
