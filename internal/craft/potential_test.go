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

func potentialFixture() (*TargetPlanner, CraftAction) {
	it := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, BaseType: "Topaz Ring"}
	engine := &htc.Item{MaxPrefixes: 3, MaxSuffixes: 3}
	p := &TargetPlanner{in: Inputs{Item: it}, it: engine, mods: map[string]TargetMod{}, requiredGroups: map[string][]string{}}
	a := CraftAction{Step: htc.Step{Currency: "annul", Name: "Orb of Annulment"}, Offers: 1, Evidence: "Verified", Cost: 1, Known: true}
	for i, text := range []string{"life", "fire", "cold", "dex"} {
		it.Mods = append(it.Mods, parser.Mod{Header: i + 1, Text: text})
		m := htc.Placed{Header: i + 1, Side: "suffix", Text: text, Lines: []string{text}}
		if i == 0 {
			m.Side = "prefix"
		}
		engine.Mods = append(engine.Mods, m)
		p.add(m.Side, text, 0, nil, nil, &m)
		a.Outcomes = append(a.Outcomes, htc.Outcome{Removed: i, P: []float64{.05, .25, .5, .2}[i]})
	}
	p.choices = []targetAction{{step: a.Step, outcomes: a.Outcomes}}
	return p, a
}

func potentialValue(item *parser.Item) Valuation {
	v := 10.0
	for i, amount := range []float64{1, 8, 11, 25} {
		if !slices.ContainsFunc(item.Mods, func(m parser.Mod) bool { return m.Header == i+1 }) {
			v = amount
			break
		}
	}
	return Valuation{Divine: v, Confidence: Medium}
}

func TestPotentialWeighted(t *testing.T) {
	p, a := potentialFixture()
	result, err := p.Potential(context.Background(), nil, a, potentialValue)
	if err != nil {
		t.Fatal(err)
	}
	if !result.ValuesKnown || !result.OddsKnown || !result.NetKnown || result.Before != 10 || result.Cost != 1 ||
		math.Abs(result.Average-12.55) > eps || math.Abs(result.Net-1.55) > eps || result.Low != 8 || result.High != 25 ||
		result.Upside != 14 || result.Downside != 10 || result.Ahead != .2 || math.Abs(result.Behind-.3) > eps ||
		len(result.Top) != 3 || result.Top[0].Name != "Lose dex" || result.Top[0].Chance != .2 || result.Top[0].Value != 25 {
		t.Fatal("weighted sale comparison", result)
	}
	if _, err := p.Potential(context.Background(), []string{"prefix|life"}, a, potentialValue); err == nil {
		t.Fatal("priced a route that can remove a lock")
	}
	a.Outcomes = a.Outcomes[1:]
	if _, err := p.Potential(context.Background(), nil, a, potentialValue); err == nil {
		t.Fatal("accepted a filtered table")
	}
}

func TestPotentialUnknowns(t *testing.T) {
	p, a := potentialFixture()
	r, err := p.Potential(context.Background(), nil, a, func(item *parser.Item) Valuation {
		v := potentialValue(item)
		if v.Divine == 8 {
			v.Unpriced = PricedByDefences
		}
		return v
	})
	if err != nil || r.NetKnown || r.Unknown != .25 || r.Ahead != .2 || r.Behind != .05 ||
		math.Abs(r.Average-10.55/.75) > eps || !strings.Contains(r.Detail, "lower bounds") {
		t.Fatal("unpriced mass was discarded or renormalized", r, err)
	}
	a.Known = false
	if r, err := p.Potential(context.Background(), nil, a, potentialValue); err != nil || !r.ValuesKnown || r.NetKnown || r.OddsKnown || r.CostKnown {
		t.Fatal("unknown cost treated as free", r, err)
	}
	a.Offers = 3
	if r, err := p.Potential(context.Background(), nil, a, potentialValue); err != nil || r.ValuesKnown || r.OddsKnown || r.Unknown != 1 {
		t.Fatal("multiple offers treated as one result", r, err)
	}
	a.Offers = 1
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := p.Potential(ctx, nil, a, func(it *parser.Item) Valuation { cancel(); return potentialValue(it) }); err != context.Canceled {
		t.Fatal("cancelled result", err)
	}
}

func TestPotentialActualAction(t *testing.T) {
	ctx := context.Background()
	p, err := NewTargetPlanner(ctx, Inputs{Item: item(t, "ring_dire_nail.txt"), Engine: engine(t), CurrencyCost: func(context.Context, string) (float64, bool) { return .1, true }})
	if err != nil {
		t.Fatal(err)
	}
	actions, err := p.Actions(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range actions {
		if a.Step.Name != "Exalted Orb" || a.Step.Omen != "" {
			continue
		}
		r, err := p.Potential(ctx, nil, a, func(it *parser.Item) Valuation {
			v := 2.0
			if len(it.Mods) > len(p.in.Item.Mods) {
				v = 3
			}
			return Valuation{Divine: v, Confidence: High}
		})
		if err != nil || !r.ValuesKnown || !r.OddsKnown || r.Ahead <= 0 || math.Abs(r.Ahead+r.Unknown-1) > eps || len(r.Top) != 3 || r.Top[0].Name == "" {
			t.Fatal("real exalted outcomes", r, err)
		}
		return
	}
	t.Fatal("missing Exalted Orb")
}
