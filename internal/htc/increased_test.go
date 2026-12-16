package htc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// gameRing is corpus rings/029 as the game's advanced copy prints it under its Lightning catalyst:
// tags in every header, "— 20% Increased" on the modifiers the quality applies to (the implicit,
// Electrocuting and of the Rainbow), and their rolls printed before the increase, inside the data's
// ranges: Electrocuting's 66 in [60,71], the Rainbow's line rainbow (its 15 at the bottom of [15,16]).
// The header named unmarked is printed without the marker.
func gameRing(unmarked, rainbow string) string {
	mark := func(name string) string {
		if name == unmarked {
			return ""
		}
		return " — 20% Increased"
	}
	return "Item Class: Rings\nRarity: Rare\nSoul Finger\nTopaz Ring\n--------\n" + lightning20 + "\n--------\n" +
		"Requires: Level 60\n--------\nItem Level: 82\n--------\n" +
		"{ Implicit Modifier — Elemental, Lightning, Resistance" + mark("implicit") + " }\n+27(20-30)% to Lightning Resistance\n--------\n" +
		"{ Fractured Prefix Modifier \"Tempered\" (Tier: 2) — Damage, Physical, Attack }\nAdds 12(10-15) to 25(18-26) Physical Damage to Attacks\n" +
		"{ Prefix Modifier \"Electrocuting\" (Tier: 1) — Damage, Elemental, Lightning, Attack" + mark("Electrocuting") + " }\nAdds 1(1-4) to 66(60-71) Lightning damage to Attacks\n" +
		"{ Prefix Modifier \"Collector's\" (Tier: 2) — Drop }\n14(12-15)% increased Rarity of Items found\n" +
		"{ Suffix Modifier \"of Archaeology\" (Tier: 1) — Drop }\n16(15-18)% increased Rarity of Items found\n" +
		"{ Desecrated Suffix Modifier \"of the Rainbow\" (Tier: 1) — Elemental, Fire, Cold, Lightning, Resistance" + mark("of the Rainbow") + " }\n" + rainbow + "\n" +
		"{ Crafted Suffix Modifier \"of the Polar Bear\" (Tier: 3) — Elemental, Cold, Resistance }\n+31(31-35)% to Cold Resistance\n" +
		"--------\nFractured Item\n"
}

const rainbowLow = "+15(15-16)% to all Elemental Resistances"

// TestReadIncreasedMarker: the game marks each modifier its catalyst's quality applies to with
// "— N% Increased" and prints the roll before the increase. Such a modifier is read from its printed
// values against the tier's plain range; and once any header carries the marker, the marker alone
// says which modifiers are increased: an unmarked one is read plainly, whatever its tags. The tiers
// are corpus rings/029's (its manifest line), where the same ring is a converted trade listing that
// prints values after quality.
func TestReadIncreasedMarker(t *testing.T) {
	e := engine(t)
	want := []struct {
		id, tier  string
		increased int
	}{
		{"Rings/PhysicalDamage", "Tempered", 0},
		{"Rings/LightningDamage", "Electrocuting", 20},
		{"Rings/ItemFoundRarityIncreasePrefix", "Collector's", 0},
		{"Rings/ItemFoundRarityIncrease", "of Archaeology", 0},
		{"Rings/AllResistances", "of the Rainbow", 20},
		{"Rings/Essence_ColdResistance", "of the Polar Bear", 0},
	}
	for _, tc := range []struct {
		name, text string
		rainbow    int // the Rainbow's Increased
	}{
		{"every affected header marked", gameRing("", rainbowLow), 20},
		{"the Rainbow's marker missing: read plainly, 15 in [15,16]", gameRing("of the Rainbow", rainbowLow), 0},
	} {
		it, err := e.ReadText(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if err := it.Craftable(); err != nil {
			t.Errorf("%s: %v (unresolved %+v)", tc.name, err, it.Unresolved)
			continue
		}
		if len(it.Mods) != len(want) {
			t.Fatalf("%s: %d modifiers read; want %d", tc.name, len(it.Mods), len(want))
		}
		for i, w := range want {
			p := it.Mods[i]
			inc := w.increased
			if w.id == "Rings/AllResistances" {
				inc = tc.rainbow
			}
			if p.ModID != w.id || p.TierName != w.tier || p.Scaled || p.Sanctified || p.Increased != inc {
				t.Errorf("%s: modifier %d reads as %s %q, Scaled %v, Sanctified %v, Increased %d; want %s %q, not scaled, Increased %d",
					tc.name, i, p.ModID, p.TierName, p.Scaled, p.Sanctified, p.Increased, w.id, w.tier, inc)
			}
		}
		if got := it.Mods[1].Lines; len(got) != 1 || got[0] != "Adds 1 to 66 Lightning damage to Attacks" {
			t.Errorf("%s: Electrocuting's lines %q; want the printed roll", tc.name, got)
		}
		if it.CatalystType != "Lightning" || it.CatalystQuality != 20 {
			t.Errorf("%s: CatalystType %q, CatalystQuality %d; want Lightning, 20", tc.name, it.CatalystType, it.CatalystQuality)
		}
	}
	// Unmarked and above its plain range, the Rainbow is checked plainly: 19 is above of the Rainbow's
	// [15,16], the best tier, so it reads as rolled above every tier (Sanctified) and the item is
	// refused. (The converted listing, rings/029, prints the same 19 with no marker anywhere and reads
	// scaled, in [18,20].)
	it, err := e.ReadText(gameRing("of the Rainbow", "+19(15-16)% to all Elemental Resistances"))
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Mods) != len(want) {
		t.Fatalf("unmarked Rainbow at 19: %d modifiers read; want %d", len(it.Mods), len(want))
	}
	if p := it.Mods[4]; it.Craftable() == nil || p.ModID != "Rings/AllResistances" || !p.Sanctified || p.Scaled || p.Increased != 0 {
		t.Errorf("unmarked Rainbow at 19: Craftable %v, read as %s, Sanctified %v, Scaled %v, Increased %d; want refused, Sanctified, not scaled",
			it.Craftable(), p.ModID, p.Sanctified, p.Scaled, p.Increased)
	}
}

// TestReadIncreasedGloomLash: a real 1.0 game copy (the parser's fixture). Its crafted "Verisium"
// raises the explicit resistance modifiers' magnitudes by 22 %, and the three resistance headers
// print "— 22% Increased" with the rolls before the increase: +33(31-35), +29(26-30), +13(12-15).
// They read at the headers' tiers 3, 4 and 4 from those printed values.
func TestReadIncreasedGloomLash(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "parser", "testdata", "clipboard", "thirdparty", "sidekick_Gloom_Lash_30154a14.txt"))
	if err != nil {
		t.Fatal(err)
	}
	it, err := engine(t).ReadText(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Craftable(); err != nil {
		t.Fatalf("%v (unresolved %+v)", err, it.Unresolved)
	}
	got := map[string]Placed{}
	for _, p := range it.Mods {
		got[p.ModID] = p
	}
	for _, w := range []struct {
		id, tier string
		n        int
		line     string
	}{
		{"Belts/LightningResistance", "of the Maelstrom", 3, "+33% to Lightning Resistance"},
		{"Belts/FireResistance", "of the Furnace", 4, "+29% to Fire Resistance"},
		{"Belts/ChaosResistance", "of Eviction", 4, "+13% to Chaos Resistance"},
	} {
		p, ok := got[w.id]
		if !ok || p.TierName != w.tier || p.Tier != w.n || p.Increased != 22 || p.Scaled || p.Sanctified || len(p.Lines) != 1 || p.Lines[0] != w.line {
			t.Errorf("%s: read %v as %q (%d), Increased %d, Scaled %v, Sanctified %v, lines %q; want %q (%d), Increased 22, %q",
				w.id, ok, p.TierName, p.Tier, p.Increased, p.Scaled, p.Sanctified, p.Lines, w.tier, w.n, w.line)
		}
	}
	if p := got["Belts/PerfectEssence_EnchantmentHeistArmour"]; p.Increased != 0 {
		t.Errorf("the crafted Verisium: Increased %d; want 0 (its header has no marker)", p.Increased)
	}
}

// TestInputOfPrintedText: the engine is given a marked modifier's text as printed (the parser's Text
// holds the effective numbers), implicits included; with a marker anywhere the catalyst is not sent,
// so no roll check is scaled. A converted listing (no marker) still sends it. A marked modifier whose
// printed numbers cannot be put back into its text (which the parser never makes) is a Problem
// rather than a guess.
func TestInputOfPrintedText(t *testing.T) {
	p, err := parser.Parse(gameRing("", rainbowLow))
	if err != nil {
		t.Fatal(err)
	}
	in, ok := inputOf(p)
	if !ok {
		t.Fatal("not an item")
	}
	if in.Catalyst != nil {
		t.Errorf("catalyst %+v sent with markers on the item", in.Catalyst)
	}
	var lines []string
	for _, g := range in.Groups {
		lines = append(lines, g.Lines...)
		if len(g.Tags) > 0 {
			t.Errorf("header %d: tags %q sent without a catalyst", g.Header, g.Tags)
		}
	}
	for _, l := range in.Effects {
		lines = append(lines, l.Line)
	}
	for _, w := range []string{"Adds 1 to 66 Lightning damage to Attacks", "+15% to all Elemental Resistances", "+27% to Lightning Resistance"} {
		if !strings.Contains(strings.Join(lines, "\n"), w) {
			t.Errorf("lines %q; want %q among them", lines, w)
		}
	}
	if len(in.Dropped) != 0 {
		t.Errorf("dropped %q", in.Dropped)
	}

	converted, err := parser.Parse(corpusText(t, "rings/029"))
	if err != nil {
		t.Fatal(err)
	}
	if in, _ := inputOf(converted); in.Catalyst == nil || in.Catalyst.Quality != 20 {
		t.Errorf("rings/029 (no marker): catalyst %+v; want Lightning 20", in.Catalyst)
	}

	const line = "Adds 1(1-4) to 66(60-71) Lightning damage to Attacks"
	breakIt := func(change func(m *parser.Mod)) parser.Item {
		broken := *p
		broken.Mods = append([]parser.Mod(nil), p.Mods...)
		for i, m := range broken.Mods {
			if m.Name == "Electrocuting" {
				change(&broken.Mods[i])
			}
		}
		return broken
	}
	for name, change := range map[string]func(m *parser.Mod){
		"fewer printed values than numbers":  func(m *parser.Mod) { m.PrintedValues = []float64{66} },
		"Values that are not Text's numbers": func(m *parser.Mod) { m.Values = []float64{1, 80} },
	} {
		broken := breakIt(change)
		in, _ := inputOf(&broken)
		if raw, _ := json.Marshal(in.unprinted); len(in.unprinted) != 1 || in.unprinted[0] != line {
			t.Errorf("a marked modifier with %s: unprinted %s; want its line", name, raw)
		}
	}
	broken := breakIt(func(m *parser.Mod) { m.PrintedValues = []float64{66} })
	it, err := engine(t).Read(&broken)
	if err != nil {
		t.Fatal(err)
	}
	if it.Craftable() == nil || !slices.ContainsFunc(it.Problems, func(p string) bool { return strings.Contains(p, line) }) {
		t.Errorf("a marked modifier whose printed text is not known: Craftable %v, problems %q", it.Craftable(), it.Problems)
	}
}

// TestReadIncreasedWordingConstants: a marked modifier is read from every number it printed, those
// printed with a range (rolls, which the parser increases) and those without (a constant of the
// wording, "40% of Glory"; a one-value stat, "to 3"; which it leaves as printed). The engine is given
// the printed line and the header's tier reads.
func TestReadIncreasedWordingConstants(t *testing.T) {
	e := engine(t)
	for _, tc := range []struct{ name, text, id, tier, line string }{
		{"Glory, 20 %", "Item Class: Amulets\nRarity: Rare\nTest Name\nStellar Amulet\n--------\nItem Level: 80\n--------\n" +
			"{ Desecrated Prefix Modifier \"Ulaman's\" (Tier: 1) — Attack — 20% Increased }\n25(20-30)% chance for Skills to retain 40% of Glory on use\n",
			"Amulets/Desecrated_GloryChanceToNotConsume", "Ulaman's", "25% chance for Skills to retain 40% of Glory on use"},
		{"Heated, 40 %", "Item Class: Rings\nRarity: Rare\nTest Name\nRuby Ring\n--------\nItem Level: 80\n--------\n" +
			"{ Prefix Modifier \"Heated\" (Tier: 9) — Damage, Elemental, Fire, Attack — 40% Increased }\nAdds 2(1-2) to 3 Fire damage to Attacks\n",
			"Rings/FireDamage", "Heated", "Adds 2 to 3 Fire damage to Attacks"},
	} {
		it, err := e.ReadText(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(it.Mods) != 1 {
			t.Errorf("%s: Mods %+v, unresolved %+v; want one", tc.name, it.Mods, it.Unresolved)
			continue
		}
		if p := it.Mods[0]; p.ModID != tc.id || p.TierName != tc.tier || p.Increased == 0 || p.Scaled || len(p.Lines) != 1 || p.Lines[0] != tc.line {
			t.Errorf("%s: read as %s %q, Increased %d, Scaled %v, lines %q; want %s %q, increased, %q", tc.name, p.ModID, p.TierName, p.Increased, p.Scaled, p.Lines, tc.id, tc.tier, tc.line)
		}
	}
}
