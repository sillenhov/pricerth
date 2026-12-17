package price

import (
	"pricerth/internal/trade"
	"testing"
)

func TestListingCraftCopy(t *testing.T) {
	a := trade.ModAffix{Name: "of Frost", Tier: "S2"}
	m := trade.ItemMod{Description: "+30% to Cold Resistance", Affixes: []trade.ModAffix{a}}
	d := trade.ItemDetails{ItemLevel: 80, Rarity: "Magic", Mods: map[string][]trade.ItemMod{"explicitMods": {m}}}
	s := &ItemSummary{BaseType: "Steel Cap"}
	it := listingCraftCopy(d, s, "Helmets")
	if it == nil || it.MagicBaseType() != "Steel Cap" || it.Mods[0].Header != 1 || it.Mods[0].Tier != 2 {
		t.Fatal(it)
	}
	d.Sanctified = true
	if listingCraftCopy(d, s, "Helmets") != nil {
		t.Fatal("locked item")
	}
	d.Sanctified = false
	d.Mods["explicitMods"][0].Affixes = append(m.Affixes, a)
	if listingCraftCopy(d, s, "Helmets") != nil {
		t.Fatal("merged affixes cannot be reconstructed")
	}
}
