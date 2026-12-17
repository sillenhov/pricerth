package craft

import (
	"math"
	"math/rand/v2"
	"testing"
)

func TestRiskBudget(t *testing.T) {
	r := TargetRoute{Cost: 2, MaxCost: 2, Known: true, Chance: .25, Depth: 1}
	e := Economics{Initial: 4, Replacement: 4, Salvage: 1, ReplacementKnown: true, FinishedKnown: true, Finished: 40, Budget: 18}
	s := r.Risk(e)
	if s.Average != 21 || s.Profit != 19 || s.Median != 18 || s.P90 != 54 || s.WithinBudget != 1-.75*.75*.75 {
		t.Fatal(s)
	}
	rng := rand.New(rand.NewPCG(1234, 81))
	hit := 0
	for i := 0; i < 100000; i++ {
		for cost := 6; cost <= 18; cost += 6 {
			if rng.Float64() < .25 {
				hit++
				break
			}
		}
	}
	if math.Abs(float64(hit)/100000-s.WithinBudget) > .005 {
		t.Fatal("simulation disagrees", hit, s)
	}
	r.Cost = 1
	if s = r.Risk(e); !s.Conservative || s.Average != 17 {
		t.Fatal(s)
	}
	e.ReplacementKnown = false
	if s = r.Risk(e); s.AllCostsKnown || s.ProfitKnown || s.WithinBudget != .25 {
		t.Fatal(s)
	}
	r.Chance = 1
	if s = r.Risk(e); s.Median != 6 || s.P90 != 6 || s.Average != 5 || s.WithinBudget != 1 {
		t.Fatal(s)
	}
}
func TestRiskRank(t *testing.T) {
	a := TargetRoute{Known: true, Chance: .15, Cost: .1, MaxCost: .1, Depth: 3}
	b := TargetRoute{Known: true, Chance: .5, Cost: 1, MaxCost: 1, Depth: 1}
	c := TargetRoute{Known: true, Chance: .9, Cost: .01, MaxCost: .01, Depth: 1, Estimated: true}
	rs := TargetResult{Routes: []TargetRoute{a, b, c}}
	if p := rs.Policies(Safe, Economics{}); len(p) != 2 || p[0].Route.Chance != .5 {
		t.Fatal(p)
	}
	rs.Routes = rs.Routes[:2]
	if p := rs.Policies(Cheapest, Economics{}); p[0].Route.Cost != .1 {
		t.Fatal(p)
	}
	if p := rs.Policies(Fastest, Economics{}); p[0].Route.Cost != 1 {
		t.Fatal(p)
	}
	if p := rs.Policies(Profit, Economics{}); len(p) != 0 {
		t.Fatal(p)
	}
	if p := rs.Policies(Cheapest, Economics{Replacement: 10, ReplacementKnown: true}); p[0].Route.Cost != 1 {
		t.Fatal(p)
	}
	if p := rs.Policies(Safe, Economics{Budget: .05}); len(p) != 0 {
		t.Fatal(p)
	}
}
func TestMixedBudget(t *testing.T) {
	trials := []retryTrial{{hit: .2, first: 2, repeat: 2, method: "Chaos", known: true, steps: []string{"A"}}, {hit: .32, first: 3, repeat: 3, method: "Chaos", known: true, steps: []string{"B"}}}
	var best float64
	for a := 0; a <= 5; a++ {
		for b := 0; b <= 3; b++ {
			if a*2+b*3 <= 8 {
				best = max(best, 1-math.Pow(.8, float64(a))*math.Pow(.68, float64(b)))
			}
		}
	}
	s, ok := mixedRetries(trials, 8, "Chaos", 0)
	if !ok || math.Abs(s.Chance-best) > eps || s.Cost > 8 {
		t.Fatal(s, best)
	}
}
