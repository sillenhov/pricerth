package price

import (
	"pricerth/internal/parser"
	"testing"
)

func TestProjectedPropertiesRequireBaseStats(t *testing.T) {
	item := &parser.Item{Class: "Helmets", BaseType: "Ancestral Tiara"}
	next := &parser.Item{Mods: []parser.Mod{{Text: "+64 to maximum Energy Shield"}, {Text: "96% increased Energy Shield"}}}
	for _, props := range []map[string]float64{nil, {"Quality": 20}} {
		item.Properties = props
		if got, ok := ProjectProperties(item, next); ok || got != nil {
			t.Fatal("made up base defence", got)
		}
	}
	item.Properties = map[string]float64{"Energy Shield": 214}
	item.Mods = next.Mods[1:]
	if got, ok := ProjectProperties(item, next); !ok || got["Energy Shield"] != 339 {
		t.Fatal("bad projection", got)
	}
}

func TestProjectedPropertiesClearLostDamage(t *testing.T) {
	item := &parser.Item{Class: "Bows", Properties: map[string]float64{propAPS: 2, propPhysical: 10, "Fire Damage": 6, PropTotalDPS: 32, PropElementalDPS: 12}, Mods: []parser.Mod{{Text: "Adds 4 to 8 Fire Damage"}}}
	if got, ok := ProjectProperties(item, &parser.Item{}); !ok || got[PropElementalDPS] != 0 || got[PropTotalDPS] != 20 || item.Properties[PropTotalDPS] != 32 {
		t.Fatal(got)
	}
}
