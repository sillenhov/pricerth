package character

import (
	"math"
	"testing"
)

func TestAimProtectAndIncrease(t *testing.T) {
	goals := BuildGoals{"DPS": {Increase, 20}, "ES": {AtLeast, 8000}, "Speed": {Maintain, 0}}
	p := Performance{Shared: map[string]Change{"DPS": {"DPS", 100, 120}, "Speed": {"Speed", 1.3, 1.3}, "ES": {"ES", 4000, 8000}}}
	if x, ok := goals.Measure(p); !ok || !x.Complete || x.Gain != 1 {
		t.Fatal(x)
	}
	p.Shared["Speed"] = Change{"Speed", 1.3, 1.2}
	if _, ok := goals.Measure(p); ok {
		t.Fatal("movement regression")
	}
	delete(p.Shared, "Speed")
	if _, ok := goals.Measure(p); ok {
		t.Fatal("missing total")
	}
}
func TestAimMixedUpgrade(t *testing.T) {
	p := Empty()
	p.Items["Boots"] = Gear{Stats: Values{"Fire Resistance": 75}}
	goals := BuildGoals{"Fire Resistance": {Value: 75}, "Life": {Value: 100}, "Energy Shield": {Value: 100}}
	opts := []AimOption{
		{Option: Option{Key: 0, Gear: Gear{Stats: Values{"Fire Resistance": 60, "Life": 100}}, Cost: 4, Slots: []string{"Boots"}}},
		{Option: Option{Key: 1, Gear: Gear{Stats: Values{"Fire Resistance": 15, "Energy Shield": 100}}, Cost: 1, Slots: []string{"Helmet"}}, Craft: true, Chance: .8},
		{Option: Option{Key: 2, Gear: Gear{Stats: Values{"Fire Resistance": 15, "Life": 100}}, Cost: .1, Slots: []string{"Ring 1"}}, Craft: true, Chance: .25},
	}
	run := func(b float64, hold bool) []Loadout {
		list, e := p.Aim(t.Context(), opts, goals, map[string]bool{"Helmet": hold}, b, false)
		if e != nil {
			t.Fatal(e)
		}
		return list.Picks
	}
	picks := run(5, false)
	if len(picks) < 2 || !picks[0].Complete || picks[0].Cost != 5 || math.Abs(picks[0].ExpectedSpend-4.2) > 1e-8 || picks[0].Benefit() != .8 {
		t.Fatal(picks)
	}
	for _, x := range run(4, false) {
		if x.Cost > 4 || x.Complete {
			t.Fatal(x)
		}
	}
	for _, x := range run(6, true) {
		if x.Complete || x.Probability == .8 {
			t.Fatal(x)
		}
	}
}
