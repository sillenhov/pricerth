package craft

import (
	"context"
	"math"
	"pricerth/internal/htc"
	"slices"
	"strings"
	"testing"
)

func TestLeagueAllRollOrders(t *testing.T) {
	state := CraftState{Pending: []PendingMark{{Side: "prefix", Floor: 0}, {Side: "prefix", Floor: 35}, {Side: "suffix", Floor: 50}}}
	original := slices.Clone(state.Pending)
	calls := 0
	cache := map[markOrder]float64{}
	low, high, ok := markRange(state, cache, func(s CraftState) (float64, bool) {
		calls++
		if s.Pending[1].Side == "suffix" {
			return .08, true
		}
		return .4, true
	})
	if !ok || low != .08 || high != .4 || calls != 6 || !slices.Equal(state.Pending, original) {
		t.Fatal(calls, low, high, state.Pending)
	}
	if _, _, ok := markRange(state, map[markOrder]float64{}, func(s CraftState) (float64, bool) { return .25, s.Pending[1].Floor != 0 }); ok {
		t.Fatal("partial permutations exposed")
	}
}

func TestLeagueOfferCycles(t *testing.T) {
	for _, tc := range []struct {
		steps             int
		budget            float64
		n                 int
		win, avg, reserve float64
	}{
		{1, 0, 1, .25, 1, 1},
		{2, 5, 1, .25, 1, 1},
		{5, 3.99, 1, .25, 1, 1},
		{5, 4, 2, .4375, 3.25, 4},
		{5, 0, 3, 1 - .75*.75*.75, 3.25 + .75*.75*3, 7},
	} {
		x := offerLoop(tc.steps, tc.budget, 0, 1, 1, .25, 2, .75, 1)
		if x.n != tc.n || x.win != tc.win || x.average != tc.avg || x.reserve != tc.reserve {
			t.Fatal(tc, x)
		}
	}
	// A failed setup still spends. Half of the first reveal's mass permits
	// a reset, and half of those resets restore the required item.
	x := offerLoop(3, 6, 2, .5, 1, .25, 2, .5, .5)
	if x.n != 2 || x.reserve != 6 || x.win != .15625 || x.average != 3.125 {
		t.Fatal(x)
	}
	y := offerLoop(48, 100, 0, 1, 1, .25, 0, .75, 1)
	if y.n > 1 {
		t.Fatal("unpriced reset")
	}
	m := htc.Placed{Side: "prefix", ModID: "fixed", Groups: []string{"life"}}
	o := htc.Outcome{Removed: 1, P: 1, Added: &htc.Roll{ModID: "other", Side: "prefix"}}
	if !sameEssenceSlot(m, []htc.Outcome{o}, 1) {
		t.Fatal("missed restorable same-side replacement")
	}
	o.Added.Groups = []string{"life"}
	if sameEssenceSlot(m, []htc.Outcome{o}, 1) {
		t.Fatal("conflicting group")
	}
	o.Added.Groups = nil
	o.Added.Side = "suffix"
	if sameEssenceSlot(m, []htc.Outcome{o}, 1) {
		t.Fatal("different side")
	}
}

func TestLeagueAbyssRecoveryOnBramble(t *testing.T) {
	ctx := context.Background()
	it := brambleItem(t)
	p, err := NewTargetPlanner(ctx, Inputs{Item: it, Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	var g GoalSet
	for _, m := range p.it.Mods {
		id := targetID(m.Side, m.Text)
		if m.Desecrated {
			g.Remove = append(g.Remove, id)
		} else {
			g.Keep = append(g.Keep, id)
		}
	}
	g.Add = []Goal{{ID: "prefix|+# to maximum Life"}}
	opts, err := p.offerStrategies(ctx, g, 10, 6)
	if err != nil || len(opts) < 2 {
		t.Fatal(err, opts)
	}
	a, b := opts[0], opts[len(opts)-1]
	if !strings.Contains(a.Title, "3 reveals") || a.Cost > 10 || b.Cost != 3 || !strings.Contains(strings.Join(a.Steps, " "), "Omen of Light") || math.Abs(a.Chance-(1-math.Pow(1-b.Chance, 3))) > eps {
		t.Fatal(opts)
	}
	if tiny, _ := p.offerStrategies(ctx, g, 2, 6); len(tiny) != 0 {
		t.Fatal(tiny)
	}
}

func TestLeagueConditionalFinishCosts(t *testing.T) {
	a := finishAdvice(t, Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(_ context.Context, name string) (float64, bool) {
		if name == "Architect's Orb" {
			return 5, true
		}
		return 1, true
	}})
	f := finishFor(a, "Vaal Orb")
	if f == nil || f.Cost != 1 || f.FollowUp == nil || f.FollowUp.Name != "Architect's Orb" || f.FollowUp.Each != 5 {
		t.Fatal(f)
	}
}
