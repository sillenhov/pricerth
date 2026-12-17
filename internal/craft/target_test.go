package craft

import (
	"context"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func targetSolve(t *testing.T, p *TargetPlanner, goals ...Goal) TargetResult {
	t.Helper()
	r, err := p.Solve(context.Background(), goals)
	if err != nil {
		t.Fatal(err)
	}
	for i, route := range r.Routes {
		checkForecast(t, route)
		if route.Chance <= 0 || route.Chance > 1 || !finite(route.Chance) {
			t.Errorf("bad chance: %+v", route)
		}
		if route.Known {
			if len(route.StepCosts) != len(route.Steps) || route.Cost <= 0 || route.Cost > route.MaxCost+eps {
				t.Errorf("bad costs: %+v", route)
			}
		} else if route.StepCosts != nil || route.Cost != 0 || route.MaxCost != 0 {
			t.Errorf("partial costs presented as totals: %+v", route)
		}
		if i > 0 && compareTargetRoutes(r.Routes[i-1], route) > 0 {
			t.Error("wrong route order")
		}
	}
	return r
}

func TestTargetBramble(t *testing.T) {
	in := Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(_ context.Context, name string) (float64, bool) {
		prices := map[string]float64{"Chaos Orb": .02, "Omen of Dextral Erasure": .001}
		if v, ok := prices[name]; ok {
			return v, true
		}
		return 5, true
	}}
	p, err := NewTargetPlanner(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := p.Limits(); a != 3 || b != 3 {
		t.Fatalf("limits %d/%d", a, b)
	}
	var keep []Goal
	var fire, cold Goal
	n := 0
	for _, m := range p.Mods() {
		if m.Current {
			n++
		}
		if m.Current && m.Side == "prefix" {
			keep = append(keep, Goal{m.ID, m.CurrentTier})
		}
		if m.Text == "+#% to Fire Resistance" {
			fire = Goal{m.ID, 0}
		}
		if m.Text == "+#% to Cold Resistance" {
			cold = Goal{m.ID, 0}
		}
	}
	if n != 6 || len(keep) != 3 || fire.ID == "" || cold.ID == "" {
		t.Fatalf("missing targets: %+v", p.Mods())
	}
	if !targetSolve(t, p, keep...).Complete {
		t.Error("existing three hybrid prefixes should already be met")
	}
	single := append(slices.Clone(keep), fire)
	r := targetSolve(t, p, single...)
	if len(r.Routes) < 2 || r.Routes[0].Loss != 0 || !strings.Contains(r.Routes[0].Steps[0], "Dextral Erasure") || math.Abs(r.Routes[0].Cost-.021) > eps {
		t.Fatalf("single %+v", r)
	}
	if !slices.ContainsFunc(r.Routes, func(r TargetRoute) bool {
		return len(r.Steps) == 1 && r.Steps[0] == "Chaos Orb" && r.Loss > 0 && strings.Contains(strings.Join(r.Notes, " "), "losing")
	}) {
		t.Error("unguarded version must disclose the risk of losing a prefix")
	}
	both := append(slices.Clone(single), cold)
	r = targetSolve(t, p, both...)
	if r.Partial || r.Complete || len(r.Routes) == 0 || len(r.Routes[0].Steps) != 2 || r.Routes[0].Cost >= r.Routes[0].MaxCost || r.Routes[0].Chance >= .5 {
		t.Fatalf("joint probability %+v", r)
	}
	if !strings.Contains(r.Routes[0].Steps[1], "either new target") {
		t.Errorf("both orders should count: %+v", r.Routes[0])
	}
	if !reflect.DeepEqual(r, targetSolve(t, p, both...)) {
		t.Fatal("repeated solve changed choices")
	}
	if !reflect.DeepEqual(in.Item, brambleItem(t)) {
		t.Fatal("solver mutated checked item")
	}
}

func TestTargetBase(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{
		Item: item(t, "ring_normal_sapphire.txt"), Engine: engine(t),
		CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	var fire, str, mana Goal
	for _, m := range p.Mods() {
		switch m.Text {
		case "+#% to Fire Resistance":
			fire = Goal{m.ID, 0}
		case "+# to Strength":
			str = Goal{m.ID, 0}
		case "+# to maximum Mana":
			mana = Goal{m.ID, 0}
		}
	}
	if r := targetSolve(t, p, fire, str); r.Partial || len(r.Routes) == 0 || !strings.HasPrefix(r.Routes[0].Steps[0], "Orb of Transmutation") || !strings.Contains(strings.Join(r.Routes[0].Steps, " "), "Essence") {
		t.Fatalf("normal to magic to rare: %+v", r)
	}
	if r := targetSolve(t, p, fire, str, mana); r.Partial || len(r.Routes) == 0 || r.Routes[0].Depth < 3 || r.Routes[0].Chance <= 0 {
		t.Fatalf("missing three-goal route from a Normal item: %q", r.Message)
	}
	if r := targetSolve(t, p, fire, fire); r.Message == "" || len(r.Routes) > 0 {
		t.Error("duplicate")
	}
	if r := targetSolve(t, p, Goal{fire.ID, 1}); r.Message == "" || len(r.Routes) > 0 {
		t.Error("tier unavailable at this level")
	}
	if r := targetSolve(t, p, Goal{"bogus", 0}); r.Message == "" || len(r.Routes) > 0 {
		t.Error("unsupported target")
	}
}

// One half of the first outcomes lose a protected prefix. Continuing only
// on the other half costs 1 + .5*4 and succeeds .5*.25 of the time.
func TestTargetConditional(t *testing.T) {
	life := htc.Placed{Side: "prefix", Text: "life", Tier: 1, Lines: []string{"life"}}
	junk := htc.Placed{Side: "suffix", Text: "junk", Tier: 1, Lines: []string{"junk"}}
	fire := htc.Roll{Side: "suffix", Text: "fire", Tier: 1}
	low := fire
	low.Tier = 3
	start := targetAction{step: htc.Step{Currency: "annul", Name: "Orb of Annulment"}, outcomes: []htc.Outcome{{P: .5, Removed: 0}, {P: .5, Removed: 1}}}
	finish := targetAction{step: exaltSteps[0], outcomes: []htc.Outcome{{P: .25, Removed: -1, Added: &fire}, {P: .75, Removed: -1, Added: &low}}}
	p := &TargetPlanner{
		in: Inputs{Item: &parser.Item{Rarity: parser.RarityRare}, CurrencyCost: func(_ context.Context, n string) (float64, bool) {
			if n == "Exalted Orb" {
				return 4, true
			}
			return 1, true
		}},
		it:      &htc.Item{Mods: []htc.Placed{life, junk}, MaxPrefixes: 3, MaxSuffixes: 3},
		mods:    map[string]TargetMod{"prefix|life": {Side: "prefix", Tiers: []int{1}}, "suffix|fire": {Side: "suffix", Tiers: []int{1, 3}}},
		choices: []targetAction{start}, quotes: map[string]Use{}, lock: make(chan struct{}, 1),
		next: map[transition]*targetState{{removed: 1, rarity: parser.RarityRare}: {mods: []htc.Placed{life}, actions: []targetAction{finish}}},
	}
	goals := []Goal{{"prefix|life", 1}, {"suffix|fire", 1}}
	r := targetSolve(t, p, goals...)
	if len(r.Routes) != 1 || r.Routes[0].Cost != 3 || r.Routes[0].MaxCost != 5 || r.Routes[0].Loss != .5 || r.Routes[0].Chance != .125 || !slices.Equal(r.Routes[0].StepCosts, []float64{1, 4}) {
		t.Fatalf("joint outcome: %+v", r)
	}
	goals[1].Tier = 0
	if r := targetSolve(t, p, goals...); len(r.Routes) != 1 || r.Routes[0].Chance != .5 {
		t.Fatalf("all tiers: %+v", r)
	}
	p.in.BudgetDivine = 4
	if r := targetSolve(t, p, goals...); len(r.Routes) != 0 || !strings.Contains(r.Message, "budget") {
		t.Fatalf("branch budget: %+v", r)
	}
	p.in.BudgetDivine = 0
	clear(p.quotes)
	ctx, cancel := context.WithCancel(context.Background())
	p.in.CurrencyCost = func(context.Context, string) (float64, bool) { cancel(); return 0, false }
	if _, err := p.Solve(ctx, goals); err != context.Canceled || len(p.quotes) > 0 {
		t.Errorf("cancellation polluted cache %v %+v", err, p.quotes)
	}
	p.in.CurrencyCost = nil
	if r := targetSolve(t, p, goals...); len(r.Routes) != 1 || r.Routes[0].Known || r.Message == "" {
		t.Fatalf("unpriced: %+v", r)
	}
}

func TestTargetClosed(t *testing.T) {
	p := brambleItem(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := NewTargetPlanner(ctx, Inputs{Item: p}); err != context.Canceled {
		t.Fatal(err)
	}
	for _, lock := range []func(*parser.Item){
		func(p *parser.Item) { p.Sanctified = true }, func(p *parser.Item) { p.Corrupted = true },
		func(p *parser.Item) { p.Mirrored = true }, func(p *parser.Item) { p.Unmodifiable = true },
		func(p *parser.Item) { p.TwiceCorrupted = true }, func(p *parser.Item) { p.Unidentified = true },
	} {
		item := *p
		lock(&item)
		if _, err := NewTargetPlanner(context.Background(), Inputs{Item: &item, Engine: engine(t)}); err == nil {
			t.Error("offered locked item")
		}
	}
}

func TestTargetExclusions(t *testing.T) {
	p := &TargetPlanner{
		it:             &htc.Item{MaxPrefixes: 3, MaxSuffixes: 3},
		mods:           map[string]TargetMod{},
		requiredGroups: map[string][]string{},
	}
	for _, name := range []string{"a", "b", "c"} {
		p.add("suffix", name, 1, nil, []string{"same"}, nil)
	}
	goals := []Goal{{"suffix|a", 1}, {"suffix|b", 1}}
	if _, msg := p.selectGoals(goals); !strings.Contains(msg, "exclude") {
		t.Error("allowed impossible pair")
	}
	p.add("suffix", "b", 1, nil, []string{"crafted:same"}, nil)
	if _, msg := p.selectGoals(goals); msg != "" {
		t.Errorf("ignored crafted alternative %q", msg)
	}
	p.it.MaxSuffixes = 2
	p.it.Mods = []htc.Placed{{Side: "suffix", Text: "c", Fractured: true}}
	if _, msg := p.selectGoals(goals); !strings.Contains(msg, "fractured") {
		t.Error("did not reserve fractured slot")
	}
}

func TestTargetIncludesProtectedRoutes(t *testing.T) {
	p := &TargetPlanner{
		in: Inputs{CurrencyCost: func(_ context.Context, s string) (float64, bool) {
			if strings.HasPrefix(s, "safe") {
				return 10, true
			}
			return 1, true
		}},
		it:   &htc.Item{Mods: []htc.Placed{{Side: "prefix", Text: "life"}, {Side: "suffix", Text: "junk"}}, MaxPrefixes: 3, MaxSuffixes: 3},
		mods: map[string]TargetMod{"prefix|life": {Side: "prefix"}, "suffix|fire": {Side: "suffix"}},
		lock: make(chan struct{}, 1), quotes: map[string]Use{},
	}
	hit := htc.Outcome{Removed: 1, P: .5, Added: &htc.Roll{Side: "suffix", Text: "fire"}}
	for i := range 10 {
		for _, kind := range []string{"safe", "risky"} {
			miss := htc.Outcome{P: .5, Removed: 1, Added: &htc.Roll{Side: "suffix", Text: "other"}}
			if kind == "risky" {
				miss.Removed = 0
			}
			p.choices = append(p.choices, targetAction{step: htc.Step{Name: kind + string(rune('a'+i))}, outcomes: []htc.Outcome{hit, miss}})
		}
	}
	r := targetSolve(t, p, Goal{ID: "prefix|life"}, Goal{ID: "suffix|fire"})
	if len(r.Routes) != 16 || r.Routes[7].Loss != .5 || r.Routes[8].Loss != 0 {
		t.Fatalf("protected choices missing %+v", r)
	}
}
