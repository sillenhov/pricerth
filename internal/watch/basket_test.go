package watch

import (
	"pricerth/internal/craft"
	"testing"
)

func TestMaterialBranches(t *testing.T) {
	r := craft.TargetRoute{Steps: []string{"A", "B", "C", "D"}, Supplies: []craft.Supply{{Currency: "Regal Orb"}, {Currency: "Exalted Orb"}, {Currency: "Exalted Orb", Omen: "Omen of Light"}, {Currency: "Exalted Orb"}}, Forecast: []craft.StepForecast{
		{Branches: []craft.RollBranch{{Next: 2, Probability: .25}, {Next: 3, Probability: .5}}},
		{Branches: []craft.RollBranch{{Next: 4, Probability: 1}}},
		{Branches: []craft.RollBranch{{Next: 4, Probability: 1}}}, {}}}
	ms := r.Materials()
	if len(ms) != 3 || ms[1].Quantity != 2 || ms[1].Mean != 1.5 || ms[2].Mean != .5 {
		t.Fatal(ms)
	}
}
