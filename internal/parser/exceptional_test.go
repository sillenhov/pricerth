package parser

import (
	"strings"
	"testing"
)

// TestParseExceptional: "Exceptional " leads the base line of a drop with a socket more than its class
// allows or quality above 20 %, until it is identified as Magic or Rare; the trade site's baseType
// has no such word ("Unknown item base type" otherwise). It is removed from a Normal item's and an
// unidentified item's base type, as the reference overlay does (Parser.ts parseExceptional), and
// Exceptional says it was there. The fixture (in rebuilt/, see its NOTE.md) is rebuilt from a live
// trade listing (typeLine "Exceptional Warlord Cuirass", baseType "Warlord Cuirass"). The identified rows are made up: the
// game drops the word on identification, and the rule must not touch what an identified item prints.
func TestParseExceptional(t *testing.T) {
	it := parseFixture(t, "rebuilt/gear_Exceptional_Warlord_Cuirass.txt")
	expect(t, "Rarity", it.Rarity, RarityNormal)
	expect(t, "BaseType", it.BaseType, "Warlord Cuirass")
	expect(t, "Exceptional", it.Exceptional, true)
	expect(t, "Quality", it.Quality, 20)
	expect(t, "RuneSockets", it.RuneSockets, 3)
	expect(t, "Corrupted", it.Corrupted, true)

	// "Exceptional Verisium" is a currency whose name holds the word (gamedata's item list); a
	// Currency item is never stripped.
	cur, err := Parse("Item Class: Stackable Currency\nRarity: Currency\nExceptional Verisium\n--------\nStack Size: 1/10\n")
	if err != nil {
		t.Fatal(err)
	}
	if cur.BaseType != "Exceptional Verisium" || cur.Exceptional {
		t.Errorf("Exceptional Verisium: BaseType %q, Exceptional %v; want it as printed", cur.BaseType, cur.Exceptional)
	}

	head := func(rarity, names string) string {
		return "Item Class: Body Armours\nRarity: " + rarity + "\n" + names + "\n--------\nQuality: +27% (augmented)\nArmour: 595 (augmented)\n--------\nItem Level: 81\n--------\n"
	}
	for _, tc := range []struct {
		name, text, name2, base string
		exceptional             bool
	}{
		{"unidentified Rare", head("Rare", "Exceptional Warlord Cuirass") + "Unidentified\n", "", "Warlord Cuirass", true},
		{"unidentified Magic", head("Magic", "Exceptional Warlord Cuirass") + "Unidentified\n", "", "Warlord Cuirass", true},
		{"unidentified Unique", head("Unique", "Exceptional Warlord Cuirass") + "Unidentified\n", "", "Warlord Cuirass", true},
		{"Normal without the word", head("Normal", "Warlord Cuirass"), "", "Warlord Cuirass", false},
		{"Normal, Superior", head("Normal", "Superior Warlord Cuirass"), "", "Warlord Cuirass", false},
		{"identified Rare (made up)", head("Rare", "Gloom Shell\nExceptional Warlord Cuirass") + "+20(15-25) to maximum Life\n", "Gloom Shell", "Exceptional Warlord Cuirass", false},
		{"identified Magic (made up)", head("Magic", "Exceptional Warlord Cuirass of the Whelpling") + "+20(15-25) to maximum Life\n", "", "Exceptional Warlord Cuirass of the Whelpling", false},
	} {
		it, err := Parse(tc.text)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if it.BaseType != tc.base || it.Name != tc.name2 || it.Exceptional != tc.exceptional || it.Quality != 27 {
			t.Errorf("%s: Name %q, BaseType %q, Exceptional %v, Quality %d; want %q, %q, %v, 27", tc.name, it.Name, it.BaseType, it.Exceptional, it.Quality, tc.name2, tc.base, tc.exceptional)
		}
	}
}

// TestParsePricedValues pins three values pricing compares: the rune sockets counted from the
// Sockets line, a tablet's uses (its implicit's two lines folded into one modifier whose one value is
// the count), and quality above 20 %.
func TestParsePricedValues(t *testing.T) {
	const armour = "Item Class: Body Armours\nRarity: Normal\nWarlord Cuirass\n--------\n%s--------\nItem Level: 81\n--------\n"
	for _, tc := range []struct {
		name, props      string
		sockets, quality int
	}{
		{"three sockets", "Quality: +20% (augmented)\n--------\nSockets: S S S \n", 3, 20},
		{"no Sockets line", "Quality: +20% (augmented)\n", 0, 20},
		{"quality 27", "Quality: +27% (augmented)\n--------\nSockets: S S \n", 2, 27},
	} {
		it, err := Parse(strings.Replace(armour, "%s", tc.props, 1))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if it.RuneSockets != tc.sockets || it.Quality != tc.quality {
			t.Errorf("%s: RuneSockets %d, Quality %d; want %d, %d", tc.name, it.RuneSockets, it.Quality, tc.sockets, tc.quality)
		}
	}

	tablets := map[string]struct {
		text string
		uses float64
	}{
		"thirdparty/ee2_Planar_Challenge_b876d212.txt":             {"Adds a Mirror of Delirium to a Map\n17 uses remaining", 17},
		"thirdparty/sidekick_Eerie_Secrets_90952508.txt":           {"Adds Irradiated to a Map\n10 uses remaining", 10},
		"thirdparty/sidekick_Freedom_of_Faith_e8d13279.txt":        {"Adds Ritual Altars to a Map\n5 uses remaining", 5},
		"thirdparty/sidekick_Mythic_Anthem_7855bd4a.txt":           {"Adds an Otherworldy Breach to a Map\n10 uses remaining", 10},
		"thirdparty/sidekick_Transcendental_Judgment_6917f189.txt": {"Adds Ritual Altars to a Map\n10 uses remaining", 10},
		"thirdparty/sidekick_Transcendental_Judgment_e83d3135.txt": {"Adds Ritual Altars to a Map\n10 uses remaining", 10},
		"thirdparty/sidekick_Transcendental_Myth_acc5d290.txt":     {"Empowers the Map Boss of a Map\n10 uses remaining", 10},
		"thirdparty/sidekick_Voidtouched_Invocation_2419c8d9.txt":  {"Adds Ritual Altars to a Map\n10 uses remaining", 10},
	}
	n := 0
	for _, f := range fixtureFiles(t) {
		it := parseFixture(t, f)
		if it.Class != "Tablet" {
			continue
		}
		n++
		w, ok := tablets[f]
		if !ok {
			t.Errorf("%s: a tablet this test does not list", f)
			continue
		}
		checkTablet(t, f, it, w.text, w.uses)
	}
	if n != len(tablets) {
		t.Errorf("%d tablet fixtures; want %d", n, len(tablets))
	}
	// A live unique tablet, one use left: "use", singular, and a trailing space after "Map".
	for _, body := range []string{
		"{ Implicit Modifier }\nAdds Irradiated to a Map \n1 use remaining\n",
		"Adds Irradiated to a Map (implicit)\n1 use remaining (implicit)\n",
	} {
		it, err := Parse("Item Class: Tablet\nRarity: Unique\nTest Name\nIrradiated Tablet\n--------\nItem Level: 80\n--------\n" + body +
			"--------\nCan be used in a personal Map Device to add modifiers to a Map.\n")
		if err != nil {
			t.Fatal(err)
		}
		checkTablet(t, "one use left", it, "Adds Irradiated to a Map\n1 use remaining", 1)
	}
}

func checkTablet(t *testing.T, name string, it *Item, text string, uses float64) {
	t.Helper()
	if len(it.Mods) == 0 {
		t.Errorf("%s: no mods", name)
		return
	}
	m := it.Mods[0]
	if m.Type != ModImplicit || m.Text != text || len(m.Values) != 1 || m.Values[0] != uses {
		t.Errorf("%s: first mod %s %q, Values %v; want an implicit %q with Values [%v]", name, m.Type, m.Text, m.Values, text, uses)
	}
}
