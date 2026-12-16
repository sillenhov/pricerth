package craft

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func rated(x float64) Valuation { return Valuation{Divine: x, Low: x, High: x, Confidence: High} }

func TestPlanConditionalCosts(t *testing.T) {
	h := &parser.Item{}
	v := &variant{kind: KindAnnul, step: htc.Step{Name: "Orb of Annulment"}, cost: 1, costKnown: true, odds: OddsExact,
		outs: []prepared{{p: .25, removed: "A", removedIdx: 1, hyp: h}, {p: .75, removed: "B", removedIdx: 2, hyp: h}}}
	second := &variant{kind: KindExalt, step: exaltSteps[0], cost: 2, costKnown: true, odds: OddsExact,
		outs: []prepared{{p: .8, added: "cold", hyp: h}, {p: .2, added: "fire", hyp: h}}}
	after := map[int][]continuation{
		1: {{second, []Valuation{rated(40), rated(5)}}},
		2: {{second, []Valuation{rated(10), rated(4)}}},
	}
	ad := &advisor{v0: rated(10), vals: map[*variant][]Valuation{v: {rated(8), rated(11)}}}
	ad.in.BudgetDivine = 3
	p, c := ad.route(v, after)
	// Remove A: pay 3, E[value]=33. Remove B: pay 1, keep 11.
	if p == nil || math.Abs(p.Net-5) > eps || p.MaxCost != 3 || p.Cost != 1.5 || p.Ahead != .2 || p.Guarded != 1.75 || p.Branches[1].Next != "" || c.predicted != 40 {
		t.Fatalf("plan %+v check %+v", p, c)
	}
	ad.in.BudgetDivine = 2.99
	if p, _ := ad.route(v, after); p != nil {
		t.Fatal("budget must cover the most expensive branch")
	}
	ad.in.BudgetDivine = 0
	after[1][0].vals[0] = Valuation{Unpriced: NoPrice}
	if p, _ := ad.route(v, after); p != nil {
		t.Fatal("missing values treated as priced")
	}
}

type checkingValuer struct {
	*fake
	checks int
	cancel context.CancelFunc
	asks   []float64
}

func (v *checkingValuer) OutcomeAsks(ctx context.Context, p *parser.Item, _ func(time.Duration)) ([]float64, error) {
	v.checks++
	if v.cancel != nil {
		v.cancel()
	}
	return v.asks, ctx.Err()
}

func TestMarketCheckAdvice(t *testing.T) {
	v := &variant{kind: KindExalt, step: exaltSteps[0], costKnown: true, cost: .1, odds: OddsExact, outs: []prepared{
		{p: .7, hyp: &parser.Item{}, added: "life"}, {p: .3, hyp: &parser.Item{}, added: "mana"},
	}}
	cv := &checkingValuer{fake: &fake{}, asks: []float64{1, 1.1, 1.5}}
	ad := &advisor{ctx: context.Background(), in: Inputs{Value: cv, CheckMarket: true}, base: Advice{Final: true}, v0: rated(1), vals: map[*variant][]Valuation{v: {rated(4), rated(6)}}, groups: []*group{{kind: KindExalt, vars: []*variant{v}}}}
	a, err := ad.finish()
	if err != nil || a.Market == nil || a.Market.Predicted != 4 || a.Market.Median != 1.1 || !a.Market.Conflict || a.Verdict.ID != VMarketConflict || cv.checks != 1 || a.Steps[0].Standing == Best {
		t.Fatalf("evidence %+v err %v", a, err)
	}
	if !strings.Contains(Render(a, nil)[0].Text, "Hold off") {
		t.Fatal("conflict hidden")
	}
	cv.asks = cv.asks[:2]
	a, err = ad.finish()
	if err != nil || a.Verdict.ID != VBest || a.Market.Conflict {
		t.Fatal("thin evidence overruled model")
	}
	ad.in.CheckMarket = false
	a, _ = ad.finish()
	if a.Market != nil || cv.checks != 2 {
		t.Fatal("disabled check ran")
	}
	ad.in.CheckMarket = true
	ad.base.BudgetDivine = .05
	a, _ = ad.finish()
	if a.Verdict.ID != VOverBudget || a.OverBudget != 1 || cv.checks != 2 {
		t.Fatal("expensive option checked")
	}
	ad.base.BudgetDivine = 0
	ad.ctx, cv.cancel = context.WithCancel(context.Background())
	if a, err = ad.finish(); err != context.Canceled || a != nil {
		t.Fatal("cancelled advice returned")
	}
}

func TestPlanEngineOnFullRing(t *testing.T) {
	p := item(t, "ring_skull_whorl.txt")
	// Only the two currencies are priced. Every actual replacement, unlike
	// the original modifier set, is worth more to this test buyer.
	f := &checkingValuer{fake: &fake{costs: map[string]float64{"Orb of Annulment": .04, "Exalted Orb": .02}}}
	before := memoKey(p)
	f.value = func(h *parser.Item) Valuation {
		if memoKey(h) == before {
			return rated(2)
		}
		if len(h.Mods) < len(p.Mods) {
			return rated(1)
		}
		return rated(5)
	}
	a, err := Advise(context.Background(), Inputs{Item: p, Engine: engine(t), Value: f, Plan: true, BudgetDivine: .06, CheckMarket: true})
	if err != nil || a.Plan == nil || a.Verdict.ID != VPlan || f.checks != 1 {
		t.Fatalf("verdict %+v plan %+v err %v checks %d", a.Verdict, a.Plan, err, f.checks)
	}
	var mass float64
	for _, b := range a.Plan.Branches {
		mass += b.P
		if b.Cost > .06+eps || b.Removed == "" || b.Next != "Exalted Orb" {
			t.Fatalf("branch %+v", b)
		}
	}
	if len(a.Plan.Branches) < 2 || math.Abs(mass-1) > 1e-9 {
		t.Fatalf("branches %+v", a.Plan)
	}
	if !strings.Contains(Render(a, nil)[0].Text, "Best plan") {
		t.Fatal("missing plan")
	}
}
