package craft

import (
	"context"
	"pricerth/internal/character"
	"pricerth/internal/htc"
	"reflect"
	"testing"
)

func TestOutcomesBramble(t *testing.T) {
	ctx := t.Context()
	p, err := NewTargetPlanner(ctx, Inputs{Item: brambleItem(t), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	req := OutcomeRequest{Minimum: character.Values{"Evasion Rating": 1400, "Energy Shield": 450, ElementalTotal: 33}, Budget: 30}
	a, err := p.Outcomes(ctx, req)
	if err != nil || len(a.Plans) == 0 || !a.Plans[0].Complete || len(a.Plans[0].Goals.Keep) != 4 {
		t.Fatalf("checked item %+v %v", a, err)
	}
	req.Minimum[ElementalTotal] = 80
	req.Goals.Rules.FreeSuffixes = 1
	a, err = p.Outcomes(ctx, req)
	if err != nil || len(a.Plans) == 0 {
		t.Fatal("no combination")
	}
	if got := a.Plans[0]; !got.Estimated || !got.Conditional || got.Chance <= 0 || len(got.Goals.Rules.Minimum) != 2 {
		t.Fatal(got)
	}
	if safe, err := p.Explore(ctx, a.Plans[0].Goals, 30, 8); err != nil || safe.Ordinary != nil {
		t.Fatal("partial tier leaked into protected policy", safe, err)
	}
	for _, x := range a.Plans {
		if !meets(x.High, req.Minimum) || x.Reserve > 30 || !x.Conditional && !meets(x.Floor, req.Minimum) || x.Goals.Rules.FreeSuffixes != 1 {
			t.Fatal(x)
		}
	}
	if !reflect.DeepEqual(p.in.Item, brambleItem(t)) {
		t.Fatal("mutated item")
	}
	req.Goals.Rules.FreeSuffixes = 3
	a, err = p.Outcomes(ctx, req)
	if err != nil || len(a.Plans) > 0 || a.Message == "" {
		t.Fatal(a, err)
	}
	ctx, stop := context.WithCancel(ctx)
	stop()
	if _, err = p.Outcomes(ctx, req); err != context.Canceled {
		t.Fatal(err)
	}
}
func TestOutcomesRollFraction(t *testing.T) {
	r := &htc.Roll{Side: "prefix", Text: "+# to maximum Life", Tier: 1, Ranges: [][2]float64{{40, 49}}}
	p := TargetPlanner{pools: []targetAction{{outcomes: []htc.Outcome{{Added: r, P: 1}}}}}
	id := targetID(r.Side, r.Text)
	if x, ok := p.RollFraction(id, 1, 47); !ok || x != .3 {
		t.Fatal(x, ok)
	}
	if _, ok := p.RollFraction(id, 2, 47); ok {
		t.Fatal("unknown tier")
	}
	r.Ranges[0][0] = 40.5
	if _, ok := p.RollFraction(id, 1, 47); ok {
		t.Fatal("fractional")
	}
}
