package craft

import (
	"slices"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func fireRoll(tier int, name string) *htc.Roll {
	return &htc.Roll{ModID: "Rings/FireResistance", Side: "suffix", Source: "normal", Text: "+#% to Fire Resistance",
		Ranges: [][2]float64{{26, 30}}, Tier: tier, TierName: name, ItemLevel: 48}
}

// addedMod returns the one mod of hyp that p does not have.
func addedMod(t *testing.T, p, hyp *parser.Item) parser.Mod {
	t.Helper()
	if len(hyp.Mods) != len(p.Mods)+1 {
		t.Fatalf("hyp has %d mods, want %d", len(hyp.Mods), len(p.Mods)+1)
	}
	return hyp.Mods[len(hyp.Mods)-1]
}

func TestHypotheticalAddsARoll(t *testing.T) {
	p := item(t, "ring_dire_nail.txt")
	it := read(t, p)
	before := slices.Clone(modTexts(p))
	if len(p.Mods) != 5 {
		t.Fatalf("Dire Nail has %d parser mods, want 5", len(p.Mods))
	}

	hyp, removed, added, ok := hypothetical(p, it, KindExalt, htc.Outcome{P: 1, Removed: -1, Added: fireRoll(4, "of the Furnace")})
	if !ok || removed != "" || added != "+28% to Fire Resistance" {
		t.Fatalf("hypothetical = _, %q, %q, %v; want \"\", \"+28%% to Fire Resistance\", true", removed, added, ok)
	}
	m := addedMod(t, p, hyp)
	if m.Text != "+28% to Fire Resistance" || m.Affix != parser.AffixSuffix || m.Type != parser.ModExplicit ||
		m.Name != "of the Furnace" || m.Tier != 4 || !slices.Equal(m.Ranges, []parser.Range{{Min: 26, Max: 30}}) || m.Header != 6 {
		t.Errorf("added mod = %+v; want Text +28%% to Fire Resistance, suffix, explicit, of the Furnace, Tier 4, Ranges [{26 30}], Header 6", m)
	}
	if m.ItemClass != "Rings" {
		t.Errorf("added mod ItemClass = %q, want Rings (the class-specific stat variants)", m.ItemClass)
	}
	if len(p.Mods) != 5 || !slices.Equal(modTexts(p), before) {
		t.Errorf("the checked item changed: %q", modTexts(p))
	}

	hyp, _, _, ok = hypothetical(p, it, KindDesecrate, htc.Outcome{P: 1, Removed: -1, Added: fireRoll(4, "of the Furnace")})
	if !ok {
		t.Fatal("desecration: not ok")
	}
	if m := addedMod(t, p, hyp); m.Type != parser.ModDesecrated || m.Name != "of the Furnace" || m.Tier != 4 {
		t.Errorf("desecration: added mod = %+v; want desecrated, of the Furnace, Tier 4", m)
	}

	hyp, _, added, ok = hypothetical(p, it, KindEssence, htc.Outcome{P: 1, Removed: -1, Added: fireRoll(0, "")})
	if !ok || added != "+28% to Fire Resistance" {
		t.Fatalf("essence with no known tier: %q, %v", added, ok)
	}
	if m := addedMod(t, p, hyp); m.Type != parser.ModCrafted || m.Name != "" || m.Tier != 0 || m.Affix != parser.AffixSuffix {
		t.Errorf("essence with no known tier: added mod = %+v; want crafted suffix, no name, Tier 0", m)
	}

	// A roll whose text the ranges do not fit is not an item.
	bad := &htc.Roll{ModID: "X", Side: "prefix", Text: "Adds # to # Fire damage", Ranges: [][2]float64{{1, 2}}, Tier: 1, TierName: "Hot"}
	if _, _, _, ok := hypothetical(p, it, KindExalt, htc.Outcome{P: 1, Removed: -1, Added: bad}); ok {
		t.Error("an unrenderable roll gave a hypothetical item")
	}
}

func TestHypotheticalRemovesAHeaderGroup(t *testing.T) {
	p := item(t, "ring_skull_whorl.txt")
	it := read(t, p)

	hyp, removed, added, ok := hypothetical(p, it, KindAnnul, htc.Outcome{P: 1, Removed: 5})
	if !ok || removed != "13% increased Rarity of Items found" || added != "" {
		t.Fatalf("Removed 5 = _, %q, %q, %v", removed, added, ok)
	}
	if hasMod(hyp, "13% increased Rarity of Items found") || !hasMod(hyp, "14% increased Rarity of Items found") {
		t.Errorf("Removed 5: hyp mods %q", modTexts(hyp))
	}
	if len(hyp.Mods) != len(p.Mods)-1 {
		t.Errorf("Removed 5: %d mods, want %d", len(hyp.Mods), len(p.Mods)-1)
	}

	// Index 0 of htc.Item.Mods is Electrocuting, whose parser header is 2 (the implicit is header 1).
	hyp, removed, _, ok = hypothetical(p, it, KindChaos, htc.Outcome{P: 1, Removed: 0, Added: fireRoll(4, "of the Furnace")})
	if !ok || removed != "Adds 3 to 66 Lightning damage to Attacks" {
		t.Fatalf("Removed 0 = _, %q, _, %v", removed, ok)
	}
	if hasMod(hyp, "Adds 3 to 66 Lightning damage to Attacks") || !hasMod(hyp, "+23% to Lightning Resistance") {
		t.Errorf("Removed 0: hyp mods %q", modTexts(hyp))
	}
	if !hasMod(hyp, "+28% to Fire Resistance") || hyp.Mods[len(hyp.Mods)-1].Header != 8 {
		t.Errorf("Removed 0 + Fire Resistance: hyp mods %+v", hyp.Mods)
	}
	if !hasMod(p, "Adds 3 to 66 Lightning damage to Attacks") {
		t.Error("the checked item lost a mod")
	}
}
