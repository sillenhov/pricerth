package craft

import (
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"testing"
)

func TestCapacityPreparation(t *testing.T) {
	for _, class := range []string{"Body Armours", "Helmets", "Bows", "Shields", "Gloves", "Boots"} {
		it := &parser.Item{Class: class, ItemLevel: 82, Rarity: parser.RarityRare, Properties: map[string]float64{"Energy Shield": 400}}
		if class == "Bows" {
			it.Properties = map[string]float64{"Physical Damage": 150, "Attacks per Second": 1.5}
		}
		s := price.CandidateSummary(it, price.Deps{})
		c := price.Capacity(s)
		steps := Preparations(it, c)
		if len(steps) != 2 || steps[0].Item.Quality != 20 || steps[1].Item.RuneSockets != 1 || it.Quality != 0 || it.RuneSockets != 0 {
			t.Fatalf("%s %+v", class, steps)
		}
		if class == "Bows" && steps[0].Item.Properties[price.PropTotalDPS] != 270 {
			t.Fatal("DPS at quality")
		}
		c.EmptyKnown = true
		c.EmptySockets = 1
		it.RuneSockets = 1
		steps = Preparations(it, c)
		if len(steps) != 6 || steps[5].Material != "Perfect Iron Rune" || len(steps[5].Item.Mods) != 1 || len(it.Mods) > 0 {
			t.Fatal("rune preparation", class)
		}
	}
}

func TestPreparationSimulation(t *testing.T) {
	p := recipeTiara(t)
	it := *p.in.Item
	it.Properties = map[string]float64{"Energy Shield": 214}
	p, err := p.ForItem(t.Context(), &it)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Artificer's Orb", "Greater Iron Rune", "Armourer's Scrap"} {
		a, e := p.SimulationActions(t.Context(), nil)
		if e != nil {
			t.Fatal(e)
		}
		var use CraftAction
		for _, act := range a {
			if act.Step.Currency == "prepare" && act.Step.Name == name {
				use = act
			}
		}
		if use.Step.Name != name {
			t.Fatal("missing", name, p.Capacity())
		}
		next, e := p.Simulate(t.Context(), p.State(), nil, use, -1, 1)
		if e != nil || len(next.Affixes) != 2 {
			t.Fatal(name, e)
		}
		if name == "Artificer's Orb" && next.Item.EmptyRuneSockets != 1 {
			t.Fatal("socket not available for rune")
		}
		p, e = p.ForItem(t.Context(), next.Item)
		if e != nil {
			t.Fatal(e)
		}
	}
	out := p.State().Item
	if it.Quality != 0 || it.RuneSockets != 0 || it.Properties["Energy Shield"] != 214 || out.Quality != 20 || out.RuneSockets != 1 || out.EmptyRuneSockets != 0 || out.Properties["Energy Shield"] <= 257 {
		t.Fatal(out.Quality, out.RuneSockets, out.EmptyRuneSockets, out.Properties)
	}
}
