package watch

import (
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"testing"
	"time"
)

func TestMaterialBranchesAndWatch(t *testing.T) {
	r := craft.TargetRoute{Steps: []string{"A", "B", "C", "D"}, Supplies: []craft.Supply{{Currency: "Regal Orb"}, {Currency: "Exalted Orb"}, {Currency: "Exalted Orb", Omen: "Omen of Light"}, {Currency: "Exalted Orb"}}, Forecast: []craft.StepForecast{
		{Branches: []craft.RollBranch{{Next: 2, Probability: .25}, {Next: 3, Probability: .5}}},
		{Branches: []craft.RollBranch{{Next: 4, Probability: 1}}},
		{Branches: []craft.RollBranch{{Next: 4, Probability: 1}}}, {}}}
	ms := r.Materials()
	if len(ms) != 3 || ms[1].Quantity != 2 || ms[1].Mean != 1.5 || ms[2].Mean != .5 {
		t.Fatal(ms)
	}
	now := time.Now()
	lookup := func(k category) ([]Quote, error) {
		if k.kind == "Ritual" {
			return []Quote{{"light", "Omen of Light", 4, now}}, nil
		}
		return []Quote{{"ex", "Exalted Orb", 1, now}, {"regal", "Regal Orb", 2, now}}, nil
	}
	w := project.Watch{WatchRule: project.WatchRule{Basket: ms}}
	p, e := observation(w, lookup)
	if p.Price != 8 || e != "" {
		t.Fatal(p, e)
	}
	w.Compare = &project.Projection{Chance: .5, Initial: 1, Replacement: 3}
	p, e = observation(w, lookup)
	if p.Price != 15 || e != "" {
		t.Fatal(p, e)
	}
	w.Basket[2].Name = "Missing"
	if p, e = observation(w, lookup); e == "" || p.Price != 0 {
		t.Fatal("partial", p, e)
	}
}
