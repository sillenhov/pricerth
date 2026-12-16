package craft

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func solveActions(t *testing.T, p *TargetPlanner, add []Goal, keep, remove []string) TargetResult {
	t.Helper()
	r, err := p.SolveWith(context.Background(), add, keep, remove)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTargetExplicitBramble(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{
		Item: brambleItem(t), Engine: engine(t),
		CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true },
	})
	if err != nil {
		t.Fatal(err)
	}
	var prefixes, suffixes []string
	var fire, ignite, dex, light string
	for _, m := range p.Mods() {
		if m.Current {
			if m.Side == "prefix" {
				prefixes = append(prefixes, m.ID)
			} else {
				suffixes = append(suffixes, m.ID)
			}
		}
		switch {
		case m.Text == "+#% to Fire Resistance":
			fire = m.ID
		case strings.Contains(m.Text, "Ignite Duration"):
			ignite = m.ID
		case m.Text == "+# to Dexterity":
			dex = m.ID
		case m.Text == "#% increased Evasion and Energy Shield":
			light = m.ID
		}
	}
	if fire == "" || ignite == "" || dex == "" || light == "" {
		t.Fatalf("missing targets: %+v", p.Mods())
	}
	if r := solveActions(t, p, nil, prefixes, nil); !r.Complete {
		t.Fatalf("nothing to change: %+v", r)
	}
	// An annulment without a sided omen can touch a locked prefix.
	// A reroll of the same family still fails the removal.
	r := solveActions(t, p, nil, prefixes, []string{ignite})
	if len(r.Routes) == 0 || r.Partial || r.Complete {
		t.Fatalf("remove only %+v", r)
	}
	annulled := false
	for _, route := range r.Routes {
		if route.Loss != 0 {
			t.Errorf("lock at risk: %+v", route)
		}
		for _, step := range route.Steps {
			if !strings.HasPrefix(step, "Activate Omen of Dextral") && !strings.HasPrefix(step, "Activate Omen of Whittling") {
				t.Errorf("unguarded step %q", step)
			}
		}
		if len(route.Steps) == 1 && strings.Contains(route.Steps[0], "Dextral Annulment") {
			annulled = true
			if math.Abs(route.Chance-1.0/3) > eps {
				t.Errorf("chance of selecting one of three suffixes %+v", route)
			}
		}
	}
	if !annulled {
		t.Fatalf("missing direct annul: %+v", r)
	}
	// Continue after losing either of the two unwanted suffixes. A failed
	// first annulment pays only its own cost. Both orders are valid.
	r = solveActions(t, p, nil, prefixes, []string{ignite, dex})
	if len(r.Routes) == 0 || r.Partial || r.Complete {
		t.Fatalf("two removals %+v", r)
	}
	rr := r.Routes[0]
	if !slices.ContainsFunc(r.Routes, func(route TargetRoute) bool {
		return len(route.Steps) == 2 && math.Abs(route.Chance-1.0/3) <= eps && math.Abs(route.Cost-(2+2.0*2/3)) <= eps && route.MaxCost == 4 && strings.Contains(route.Steps[1], "Continue only if")
	}) {
		t.Error("joint probability and early stop cost of the two-annul route")
	}
	// The longer policy also continues if it hits the third, unmarked
	// suffix. Two out of three orders then require the third annul.
	if rr.Depth != 3 || math.Abs(rr.Chance-1) > eps || math.Abs(rr.Cost-(4+2.0*2/3)) > eps || rr.MaxCost != 6 {
		t.Errorf("adaptive annuls %+v", rr)
	}
	r = solveActions(t, p, nil, prefixes, suffixes)
	if r.Partial || len(r.Routes) == 0 || r.Routes[0].Loss != 0 || r.Routes[0].Depth != 3 || math.Abs(r.Routes[0].Cost-6) > eps || r.Routes[0].Chance != 1 {
		t.Fatalf("remove all suffixes %+v", r)
	}
	r = solveActions(t, p, nil, suffixes, []string{light})
	if !slices.ContainsFunc(r.Routes, func(r TargetRoute) bool { return r.Chance == 1 && strings.Contains(r.Steps[0], "Omen of Light") }) {
		t.Errorf("no deterministic Light annulment %+v", r)
	}
	// One chaos roll can satisfy the replacement. Its joint probability
	// must include only rolls that remove exactly the requested suffix.
	// With no budget the plan can stop on a direct hit or continue on
	// partial success. A two-divine budget covers a guarded single roll.
	r = solveActions(t, p, []Goal{{ID: fire}}, prefixes, []string{ignite})
	if len(r.Routes) == 0 || r.Routes[0].Depth != 3 || r.Routes[0].Cost >= r.Routes[0].MaxCost || r.Routes[0].Loss > 0 || !slices.ContainsFunc(r.Routes, func(a TargetRoute) bool {
		return len(a.Steps) == 2 && a.Cost < a.MaxCost && a.Loss == 0 && a.Cost/a.Chance > r.Routes[0].Cost/r.Routes[0].Chance
	}) {
		t.Fatalf("missing adaptive or two-step replacement in %d routes", len(r.Routes))
	}
	p.in.BudgetDivine = 2
	r = solveActions(t, p, []Goal{{ID: fire}}, prefixes, []string{ignite})
	if len(r.Routes) == 0 || r.Partial || r.Complete {
		t.Fatalf("replace suffix %+v", r)
	}
	var joint float64
	for _, a := range p.choices {
		if a.step.Name != "Chaos Orb" || a.step.Omen != "OmenofDextralErasure" {
			continue
		}
		for _, o := range a.outcomes {
			m := p.it.Mods[o.Removed]
			if targetID(m.Side, m.Text) == ignite && targetID(o.Added.Side, o.Added.Text) == fire {
				joint += o.P
			}
		}
	}
	if joint <= 0 || !slices.ContainsFunc(r.Routes, func(r TargetRoute) bool {
		return len(r.Steps) == 1 && strings.Contains(r.Steps[0], "Dextral Erasure") && math.Abs(r.Chance-joint) < eps
	}) {
		t.Errorf("expected %.5g single-step replacement, got %+v", joint, r)
	}
	for _, route := range r.Routes {
		if route.Loss != 0 {
			t.Error("one of the three locked prefixes was at risk")
		}
	}
}

func TestTargetExactLocks(t *testing.T) {
	keep := htc.Placed{Side: "prefix", Text: "life", Tier: 3, Lines: []string{"life"}}
	remove := htc.Placed{Side: "suffix", Text: "junk", Tier: 1, Lines: []string{"junk"}}
	fire := htc.Roll{Side: "suffix", Text: "fire", Tier: 1}
	life := htc.Roll{Side: "prefix", Text: "life", Tier: 1}
	junk := htc.Roll{Side: "suffix", Text: "junk", Tier: 1}
	cost := func(context.Context, string) (float64, bool) { return 1, true }
	p := &TargetPlanner{
		in:   Inputs{Item: &parser.Item{Rarity: parser.RarityRare}, CurrencyCost: cost},
		it:   &htc.Item{Mods: []htc.Placed{keep, remove}, MaxPrefixes: 1, MaxSuffixes: 1},
		mods: map[string]TargetMod{"prefix|life": {Side: "prefix", Current: true}, "suffix|junk": {Side: "suffix", Current: true}, "suffix|fire": {Side: "suffix"}},
		lock: make(chan struct{}, 1), quotes: map[string]Use{},
	}
	lock := []string{"prefix|life"}
	drop := []string{"suffix|junk"}
	add := []Goal{{ID: "suffix|fire"}}
	p.choices = []targetAction{{step: htc.Step{Name: "Chaos Orb"}, outcomes: []htc.Outcome{{P: .99, Removed: 1, Added: &fire}, {P: .01, Removed: 0, Added: &life}}}}
	r := solveActions(t, p, add, lock, drop)
	if r.Complete || len(r.Routes) > 0 || !strings.Contains(r.Message, "locked") {
		t.Errorf("re-rolling the same family breaks a lock: %+v", r)
	}
	// A matching family rolled back onto the item does not count as removed.
	p.choices[0].outcomes = []htc.Outcome{{P: .8, Removed: 1, Added: &junk}, {P: .2, Removed: 1, Added: &fire}}
	r = solveActions(t, p, nil, lock, drop)
	if len(r.Routes) != 1 || r.Routes[0].Chance != .2 {
		t.Fatalf("readded family %+v", r)
	}
	// An unlocked first action must not lead to an unsafe second action.
	p.choices = []targetAction{{step: htc.Step{Name: "Orb of Annulment", Currency: "annul"}, outcomes: []htc.Outcome{{P: 1, Removed: 1}}}}
	p.next = map[transition]*targetState{{removed: 1, rarity: parser.RarityRare}: {mods: []htc.Placed{keep}, actions: []targetAction{{step: htc.Step{Name: "Chaos Orb"}, outcomes: []htc.Outcome{{P: .9, Removed: -1, Added: &fire}, {P: .1, Removed: 0, Added: &life}}}}}}
	if r := solveActions(t, p, add, lock, drop); len(r.Routes) > 0 || !strings.Contains(r.Message, "locked") {
		t.Errorf("unsafe second step %+v", r)
	}
	if r := solveActions(t, p, nil, lock, lock); r.Complete || len(r.Routes) > 0 || r.Message == "" {
		t.Errorf("lock and remove %+v", r)
	}
	m := p.mods[drop[0]]
	m.Fractured = true
	p.mods[drop[0]] = m
	if r := solveActions(t, p, nil, nil, drop); r.Complete || len(r.Routes) > 0 || !strings.Contains(r.Message, "fractured") {
		t.Errorf("fractured %+v", r)
	}
}

// A single roll can solve both goals. A conditional plan must count the
// direct win once, spend nothing further on it, and include the failures.
func TestTargetDirectAndConditional(t *testing.T) {
	junk := htc.Placed{Side: "suffix", Text: "junk", Lines: []string{"junk"}}
	other := htc.Placed{Side: "suffix", Text: "other", Lines: []string{"other"}}
	fire := htc.Roll{Side: "suffix", Text: "fire", ModID: "fire"}
	first := targetAction{step: htc.Step{Currency: "chaos", Name: "Chaos Orb"}, outcomes: []htc.Outcome{
		{P: .25, Removed: 0, Added: &fire},
		{P: .5, Removed: 1, Added: &fire},
		{P: .25, Removed: 0, Added: &htc.Roll{Side: "suffix", Text: "junk"}},
	}}
	second := targetAction{step: htc.Step{Currency: "annul", Name: "Orb of Annulment"}, outcomes: []htc.Outcome{{P: .5, Removed: 0}, {P: .5, Removed: 1}}}
	p := &TargetPlanner{
		in:   Inputs{Item: &parser.Item{Rarity: parser.RarityRare}, CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }},
		it:   &htc.Item{Mods: []htc.Placed{junk, other}, MaxSuffixes: 2},
		mods: map[string]TargetMod{"suffix|junk": {Side: "suffix", Current: true}, "suffix|fire": {Side: "suffix", Text: "fire"}},
		lock: make(chan struct{}, 1), quotes: map[string]Use{}, choices: []targetAction{first},
		next: map[transition]*targetState{{removed: 1, added: "fire", rarity: parser.RarityRare}: {
			mods: []htc.Placed{junk, {Side: "suffix", Text: "fire", ModID: "fire"}}, actions: []targetAction{second},
		}},
	}
	r := solveActions(t, p, []Goal{{ID: "suffix|fire"}}, nil, []string{"suffix|junk"})
	if len(r.Routes) != 2 || r.Routes[0].Chance != .5 || r.Routes[0].Cost != 1.5 || r.Routes[0].MaxCost != 2 || r.Routes[1].Chance != .25 || r.Routes[1].Cost != 1 {
		t.Fatalf("expected direct success .25 plus conditional success .5×.5, got %+v", r)
	}
}

func TestTargetSingleMark(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(_ context.Context, n string) (float64, bool) {
		if n == "Incurable Hide" {
			return .4, true
		}
		return 0, false
	}})
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	var ignite, fire, desecrated string
	for _, m := range p.Mods() {
		switch {
		case strings.Contains(m.Text, "Ignite Duration"):
			ignite = m.ID
		case m.Text == "+#% to Fire Resistance":
			fire = m.ID
		case m.Current:
			keep = append(keep, m.ID)
		}
		if m.Text == "#% increased Evasion and Energy Shield" {
			desecrated = m.ID
		}
	}
	if len(keep) != 5 || ignite == "" || fire == "" {
		t.Fatal("missing test modifiers")
	}
	solve := func() TargetResult { return solveActions(t, p, []Goal{{ID: fire}}, keep, []string{ignite}) }
	r := solve()
	if len(r.Routes) != 0 || len(r.Marks) != 2 || !strings.Contains(r.MarkTarget, "Ignite Duration") || !r.Marks[0].Known || r.Marks[0].Cost != .4 || r.Marks[1].Known {
		t.Fatalf("expected separate permanent choices with five hard locks: %+v", r)
	}
	for _, m := range r.Marks {
		if m.Chance <= 0 || m.Chance >= 1 {
			t.Errorf("must still roll fire: %+v", m)
		}
	}
	if r := solveActions(t, p, nil, nil, []string{desecrated}); len(r.Marks) > 0 {
		t.Fatal("offered a mark for a desecrated modifier")
	}
	p.in.BudgetDivine = .2
	if r := solve(); len(r.Marks) != 1 || r.Marks[0].Known {
		t.Fatal("budget or unknown cost")
	}
	p.in.Item.FracturedItem = true
	if r := solve(); len(r.Marks) > 0 {
		t.Fatal("offered a mark on fractured gear")
	}
}
