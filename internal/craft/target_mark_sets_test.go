package craft

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
)

func TestTargetMarkSetWeightedOutcomes(t *testing.T) {
	ctx := context.Background()
	goals := targetSet{
		goals: []Goal{{ID: "suffix|A", Tier: 1}, {ID: "suffix|B"}, {ID: "suffix|X"}},
		masks: map[string]uint{"suffix|A": 1, "suffix|B": 2, "suffix|X": 4},
		want:  3, remove: 4, all: 7,
	}
	s := CraftState{
		Affixes: []htc.Placed{{ModID: "held", Groups: []string{"locked"}}},
		Pending: []PendingMark{{Side: "suffix", Floor: 35}, {Side: "suffix", Floor: 35}},
	}
	roll := func(text string, tier, level int, weight float64, groups ...string) htc.Outcome {
		return htc.Outcome{Removed: -1, P: weight, Added: &htc.Roll{
			ModID: text, Text: text, Side: "suffix", Tier: tier, ItemLevel: level, Groups: groups,
		}}
	}
	pool := []htc.Outcome{
		roll("A", 1, 60, .1, "shared"), roll("A", 2, 45, .2, "shared"),
		roll("B", 3, 60, .2), roll("X", 1, 60, .3), roll("Z", 1, 60, .2, "shared"),
		roll("blocked", 1, 60, .75, "locked"), roll("too low", 1, 10, .75),
	}
	check := func(want float64) {
		t.Helper()
		if got, known := markSetChance(ctx, s, goals, 0, pool); !known || math.Abs(got-want) > eps {
			t.Fatalf("got %g, known %t, want %g", got, known, want)
		}
	}
	// A then B excludes both A tiers and Z. B then A excludes only B.
	// X (an unwanted return) and A below T1 remain in the denominator.
	check(.1*.2/.5 + .2*.1/.8)
	s.Pending[0].Floor, s.Pending[1].Floor = 50, 50
	check(.1/.8*.2/.5 + .2/.8*.1/.6)
	// Removal alone succeeds if neither slot brought back X.
	goals.want = 0
	check(.1/.8*.2/.5 + .2/.8*.3/.6 + .2/.8*.2/.5)
	// A spare slot must still avoid bringing back X after hitting A.
	goals.want = 1
	check(.1/.8*.2/.5 + .2/.8*.1/.6)
	s.Pending[1].Floor = 35
	if _, ok := markSetChance(ctx, s, goals, 0, pool); ok {
		t.Fatal("mixed grades must not be silently treated as identical")
	}
	s.Pending[1].Floor = 50
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, ok := markSetChance(cancelled, s, goals, 0, pool); ok {
		t.Fatal("cancelled calculation exposed a partial result")
	}
}

func TestTargetMarkCrossSideExclusions(t *testing.T) {
	s := CraftState{Pending: []PendingMark{{Side: "prefix"}, {Side: "suffix"}}}
	goals := targetSet{
		goals: []Goal{{ID: "prefix|A"}, {ID: "suffix|B"}},
		masks: map[string]uint{"prefix|A": 1, "suffix|B": 2}, want: 3, all: 3,
	}
	pool := []htc.Outcome{
		{P: .2, Added: &htc.Roll{ModID: "A", Text: "A", Side: "prefix", Groups: []string{"blocked"}}},
		{P: .3, Added: &htc.Roll{ModID: "P", Text: "P", Side: "prefix"}},
		{P: .1, Added: &htc.Roll{ModID: "B", Text: "B", Side: "suffix"}},
		{P: .4, Added: &htc.Roll{ModID: "S", Text: "S", Side: "suffix", Groups: []string{"blocked"}}},
	}
	if chance, ok := markSetChance(context.Background(), s, goals, 1, pool); !ok || math.Abs(chance-.4) > eps {
		t.Fatal("an earlier prefix must affect the later suffix pool", chance, ok)
	}
	slices.Reverse(s.Pending)
	if chance, ok := markSetChance(context.Background(), s, goals, 1, pool); !ok || math.Abs(chance-.08) > eps {
		t.Fatal("bench order assumption must match the order of the marked affixes", chance, ok)
	}
}

func TestTargetBrambleMarkStrategies(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{
		Item: brambleItem(t), Engine: engine(t),
		CurrencyCost: func(_ context.Context, material string) (float64, bool) {
			if material == "Incurable Hide" {
				return .5, true
			}
			return 0, false
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var remove, keep []string
	var add []Goal
	var desecrated string
	for _, m := range p.Mods() {
		switch {
		case m.Text == "+#% to Fire Resistance" || m.Text == "+#% to Cold Resistance":
			add = append(add, Goal{ID: m.ID, Tier: 2})
		case m.Current && (m.Text == "+# to Dexterity" || strings.Contains(m.Text, "Ignite Duration")):
			remove = append(remove, m.ID)
		case m.Current:
			keep = append(keep, m.ID)
			if m.Text == "#% increased Evasion and Energy Shield" {
				desecrated = m.ID
			}
		}
	}
	if len(keep) != 4 || len(add) != 2 || len(remove) != 2 || desecrated == "" {
		t.Fatal("missing test modifiers")
	}
	solve := func() TargetResult { return solveActions(t, p, add, keep, remove) }
	r := solve()
	if len(r.Strategies) != 2 || len(r.Marks) != 0 || len(r.Routes) != 0 {
		t.Fatalf("multi-mark option escaped into ordinary routes or single marks: %+v", r)
	}
	for i, s := range r.Strategies {
		if !s.OddsKnown || s.Chance <= 0 || s.Chance >= 1 || s.Evidence != "Estimated" ||
			len(s.Steps) != 3 || !strings.Contains(s.Detail, "item order") || !strings.Contains(s.Steps[2], "permanent") {
			t.Fatalf("bad grade estimate %d: %+v", i, s)
		}
		if i == 0 && (!s.Known || s.Cost != 1 || !strings.Contains(s.Title, "Greater Forgemark")) ||
			i == 1 && (s.Known || s.Cost != 0 || !strings.Contains(s.Title, "Perfect Forgemark")) {
			t.Fatalf("bad grade or total %d: %+v", i, s)
		}
		// The separate step preview exposes a fresh, normalized candidate
		// table after each pick. Check both orders of the two T2+ hits.
		state := p.State()
		for _, m := range p.it.Mods {
			if slices.Contains(remove, targetID(m.Side, m.Text)) {
				state, err = state.Mark(m.Header, []string{"Incurable Hide", "Undying Hide"}[i], nil)
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		var joint float64
		for _, first := range []int{0, 1} {
			goal, branch := first, 1.0
			_, err := p.Reforge(state, func(opts []htc.Outcome) int {
				match, mass := -1, 0.0
				for k, o := range opts {
					roll := o.Added
					if targetID(roll.Side, roll.Text) == add[goal].ID && roll.Tier > 0 && roll.Tier <= 2 {
						match, mass = k, mass+o.P
					}
				}
				branch *= mass
				goal = 1 - goal
				return match
			})
			if err != nil {
				t.Fatal(err)
			}
			joint += branch
		}
		if math.Abs(joint-s.Chance) > eps {
			t.Fatalf("preview gives %.9g, planner gives %.9g", joint, s.Chance)
		}
	}
	p.in.BudgetDivine = .75
	if opts := solve().Strategies; len(opts) != 1 || opts[0].Known {
		t.Fatal("budget must include both uses, unknown prices stay unknown", opts)
	}
	if opts := solveActions(t, p, add, keep, remove[:1]).Strategies; len(opts) != 1 || opts[0].Evidence != "Unsupported" || opts[0].OddsKnown {
		t.Fatal("one mark cannot complete two additions", opts)
	}
	if opts := solveActions(t, p, nil, nil, []string{desecrated}).Strategies; len(opts) != 1 || opts[0].Evidence != "Reported" ||
		opts[0].OddsKnown || !strings.Contains(opts[0].Steps[0], "desecrated") {
		t.Fatal("reported eligibility exposed as an estimate", opts)
	}
	p.in.Item.FracturedItem = true
	if opts := solve().Strategies; len(opts) != 0 {
		t.Fatal("fractured item offered a mark set", opts)
	}
}

func TestTargetReportedEssenceMark(t *testing.T) {
	p, err := NewTargetPlanner(context.Background(), Inputs{Item: item(t, "belt_ghoul_harness.txt"), Engine: engine(t)})
	if err != nil {
		t.Fatal(err)
	}
	var remove []string
	for _, m := range p.it.Mods {
		if m.Crafted || strings.Contains(m.Text, "Lightning Resistance") {
			remove = append(remove, targetID(m.Side, m.Text))
		}
	}
	if len(remove) != 2 {
		t.Fatal("expected one crafted and one ordinary removal")
	}
	r := solveActions(t, p, nil, nil, remove)
	if len(r.Marks) != 0 || len(r.Strategies) != 1 || r.Strategies[0].Evidence != "Reported" ||
		r.Strategies[0].OddsKnown || !strings.Contains(strings.Join(r.Strategies[0].Steps, " "), "essence-crafted") {
		t.Fatalf("an uncertain mark must not be mixed into ordinary estimates: %+v", r.Strategies)
	}
}
