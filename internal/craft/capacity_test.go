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
		if len(steps) != 5 || len(steps[4].Item.Mods) != 1 || len(it.Mods) > 0 {
			t.Fatal("rune preparation", class)
		}
	}
}
