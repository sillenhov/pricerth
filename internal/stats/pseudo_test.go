package stats

import (
	"os"
	"reflect"
	"testing"

	"pricerth/internal/parser"
)

func pseudoMatch(id, text string, v float64) Match {
	return Match{ID: id, Category: "pseudo", Text: text, Value: v, Values: []float64{v}}
}

var (
	wantEleRes = func(v float64) Match {
		return pseudoMatch("pseudo.pseudo_total_elemental_resistance", "+#% total Elemental Resistance", v)
	}
	wantLife = func(v float64) Match { return pseudoMatch("pseudo.pseudo_total_life", "+# total maximum Life", v) }
	wantES   = func(v float64) Match {
		return pseudoMatch("pseudo.pseudo_total_energy_shield", "+# total maximum Energy Shield", v)
	}
)

func modsItem(class string, texts ...string) *parser.Item {
	it := &parser.Item{Class: class}
	for _, t := range texts {
		it.Mods = append(it.Mods, parser.Mod{Text: t, Type: parser.ModExplicit, ItemClass: class})
	}
	return it
}

func TestPseudo(t *testing.T) {
	tests := []struct {
		name string
		item *parser.Item
		want []Match
	}{
		{
			name: "elemental resistances weighted by element count",
			item: modsItem("Rings",
				"+10% to Fire Resistance",                                       // 10
				"+23% to Cold Resistance",                                       // 23
				"+13% to all Elemental Resistances",                             // 39
				"+20% to Fire and Cold Resistances",                             // 40
				"+11% to Cold and Chaos Resistances",                            // 11
				"-9% to Lightning Resistance",                                   // -9
				"+19% to Chaos Resistance",                                      // not elemental
				"+5% to Maximum Fire Resistance",                                // not a resistance roll
				"Allies in your Presence have +5% to all Elemental Resistances", // not yours
			),
			want: []Match{wantEleRes(114), pseudoMatch("pseudo.pseudo_total_chaos_resistance", "+#% total to Chaos Resistance", 30)},
		},
		{
			name: "flat life from every mod type",
			item: &parser.Item{Class: "Belts", Mods: []parser.Mod{
				{Text: "+45 to maximum Life", Type: parser.ModImplicit},
				{Text: "+30 to maximum Life", Type: parser.ModExplicit},
				{Text: "+12 to maximum Life", Type: parser.ModDesecrated},
				{Text: "8% increased maximum Life", Type: parser.ModExplicit},
				{Text: "Minions have +40 to maximum Life", Type: parser.ModExplicit},
			}},
			want: []Match{wantLife(87)},
		},
		{
			name: "global energy shield on jewellery",
			item: modsItem("Amulets", "+71 to maximum Energy Shield", "32% increased maximum Energy Shield"),
			want: []Match{wantES(71), pseudoMatch("pseudo.pseudo_increased_energy_shield", "#% total increased maximum Energy Shield", 32)},
		},
		{
			name: "local energy shield on armour is not a total",
			item: modsItem("Helmets", "+23 to maximum Energy Shield"),
			want: nil,
		},
		{
			name: "non-positive totals are left out",
			item: modsItem("Rings", "-9% to Fire Resistance"),
			want: nil,
		},
		{
			name: "nothing to total",
			item: modsItem("Rings", "13% increased Rarity of Items found"),
			want: nil,
		},
		{
			name: "nil item",
			item: nil,
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Pseudo(tt.item); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Pseudo() =\n %+v\nwant\n %+v", got, tt.want)
			}
		})
	}
}

func TestPseudoOnFixtures(t *testing.T) {
	tests := []struct {
		file string
		want []Match
	}{
		// Rune +36% cold, +15% fire, +29% lightning; +30 life; +30 Intelligence.
		{"gear_Blight_Shelter.txt", []Match{wantEleRes(80), pseudoMatch("pseudo.pseudo_total_intelligence", "+# total to Intelligence", 30), wantLife(30)}},
		// +34% fire; +71 global energy shield (+32% increased); +7 to all Attributes.
		{"gear_Soul_Locket.txt", []Match{wantEleRes(34),
			pseudoMatch("pseudo.pseudo_total_strength", "+# total to Strength", 7),
			pseudoMatch("pseudo.pseudo_total_dexterity", "+# total to Dexterity", 7),
			pseudoMatch("pseudo.pseudo_total_intelligence", "+# total to Intelligence", 7),
			wantES(71), pseudoMatch("pseudo.pseudo_increased_energy_shield", "#% total increased maximum Energy Shield", 32)}},
	}
	for _, tt := range tests {
		b, err := os.ReadFile("../parser/testdata/clipboard/game/" + tt.file)
		if err != nil {
			t.Fatal(err)
		}
		it, err := parser.Parse(string(b))
		if err != nil {
			t.Fatal(err)
		}
		if got := Pseudo(it); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: Pseudo() =\n %+v\nwant\n %+v", tt.file, got, tt.want)
		}
	}
}

// TestPseudoIDsInSnapshot keeps the pseudo ids and texts in step with the
// trade site's stat list.
func TestPseudoIDsInSnapshot(t *testing.T) {
	ix := snapshotIndex(t)
	for _, p := range pseudoStats {
		found := false
		for _, es := range ix.cats["pseudo"].exact {
			for _, e := range es {
				found = found || (e.id == p.id && e.text == p.text)
			}
		}
		if !found {
			t.Errorf("pseudo stat %s %q not in the stats snapshot", p.id, p.text)
		}
	}
}

func pseudoByID(item *parser.Item, id string) (Match, bool) {
	for _, m := range Pseudo(item) {
		if m.ID == id {
			return m, true
		}
	}
	return Match{}, false
}

func TestPseudoAttributesLifeMana(t *testing.T) {
	item := &parser.Item{Class: "Rings", Mods: []parser.Mod{
		{Text: "+12 to Strength and Dexterity", Type: parser.ModDesecrated},
		{Text: "+15 to Strength", Type: parser.ModImplicit},
		{Text: "+4 to all Attributes", Type: parser.ModExplicit},
		{Text: "+20 to Intelligence", Type: parser.ModRune},
		{Text: "+30 to maximum Life", Type: parser.ModExplicit},
		{Text: "+10 to maximum Mana", Type: parser.ModExplicit},
		{Text: "+8% to Chaos Resistance", Type: parser.ModExplicit},
		{Text: "+11% to Fire and Chaos Resistances", Type: parser.ModExplicit},
		{Text: "5% increased Movement Speed", Type: parser.ModExplicit},
	}}
	for id, want := range map[string]float64{
		"pseudo.pseudo_total_strength":           12 + 15 + 4,
		"pseudo.pseudo_total_dexterity":          12 + 4,
		"pseudo.pseudo_total_intelligence":       20 + 4,
		"pseudo.pseudo_total_life":               30 + 2*31, // Strength x2
		"pseudo.pseudo_total_mana":               10 + 2*24, // Intelligence x2
		"pseudo.pseudo_total_chaos_resistance":   19,
		"pseudo.pseudo_increased_movement_speed": 5,
	} {
		m, ok := pseudoByID(item, id)
		if !ok || m.Value != want || m.Category != "pseudo" {
			t.Errorf("%s = %+v (%v), want %v", id, m, ok, want)
		}
	}
	// Strength alone does not create a life total (no life part).
	only := modsItem("Rings", "+15 to Strength")
	if _, ok := pseudoByID(only, "pseudo.pseudo_total_life"); ok {
		t.Error("life total from Strength alone")
	}
	// Global energy shield pseudos are not on armour.
	for _, class := range []string{"Helmets", "Amulets"} {
		it := modsItem(class, "+71 to maximum Energy Shield", "32% increased maximum Energy Shield")
		_, flat := pseudoByID(it, "pseudo.pseudo_total_energy_shield")
		_, pct := pseudoByID(it, "pseudo.pseudo_increased_energy_shield")
		if flat != (class == "Amulets") || pct != (class == "Amulets") {
			t.Errorf("%s: flat %v pct %v", class, flat, pct)
		}
	}
}

func TestPseudoParts(t *testing.T) {
	for _, c := range []struct {
		class, text string
		want        []string
	}{
		{"Rings", "+12 to Strength and Dexterity", []string{"pseudo.pseudo_total_strength", "pseudo.pseudo_total_dexterity"}},
		{"Rings", "+4 to all Attributes", []string{"pseudo.pseudo_total_strength", "pseudo.pseudo_total_dexterity", "pseudo.pseudo_total_intelligence"}},
		{"Rings", "-10% to Fire Resistance", []string{"pseudo.pseudo_total_elemental_resistance"}},
		{"Rings", "+11% to Fire and Chaos Resistances", []string{"pseudo.pseudo_total_elemental_resistance", "pseudo.pseudo_total_chaos_resistance"}},
		{"Boots", "10% increased Movement Speed", []string{"pseudo.pseudo_increased_movement_speed"}},
		{"Rings", "+30 to maximum Life", []string{"pseudo.pseudo_total_life"}},
		{"Helmets", "+23 to maximum Energy Shield", nil},
		{"Amulets", "+23 to maximum Energy Shield", []string{"pseudo.pseudo_total_energy_shield"}},
		{"Rings", "13% increased Rarity of Items found", nil},
		{"Rings", "Allies in your Presence have +5% to all Elemental Resistances", nil},
	} {
		got := PseudoParts(c.class, parser.Mod{Text: c.text})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("PseudoParts(%q, %q) = %v, want %v", c.class, c.text, got, c.want)
		}
	}
}

func TestExplicitID(t *testing.T) {
	ix := snapshotIndex(t)
	for _, c := range []struct{ in, want string }{
		{"desecrated.stat_3299347043", "explicit.stat_3299347043"},
		{"fractured.stat_3299347043", "explicit.stat_3299347043"},
		{"explicit.stat_3299347043", "explicit.stat_3299347043"},
	} {
		if got, ok := ix.ExplicitID(c.in); !ok || got != c.want {
			t.Errorf("ExplicitID(%s) = %q, %v", c.in, got, ok)
		}
	}
	if got, ok := ix.ExplicitID("desecrated.stat_0000000000"); ok {
		t.Errorf("unknown stat mapped to %q", got)
	}
	var nilIx *Index
	if _, ok := nilIx.ExplicitID("desecrated.stat_1"); ok {
		t.Error("nil index maps")
	}
}

// PseudoContributions: what one mod adds to each pseudo total, the direct
// parts first in table order, then what other totals add (life and mana
// count Strength and Intelligence twice).
// pp is a pseudo part without its text.
func pp(id string, v float64, direct bool) PseudoPart {
	return PseudoPart{ID: id, Value: v, Direct: direct}
}

func TestPseudoContributions(t *testing.T) {
	for _, c := range []struct {
		text   string
		armour bool
		want   []PseudoPart
	}{
		{"+24% to Lightning Resistance", false, []PseudoPart{pp("pseudo.pseudo_total_elemental_resistance", 24, true)}},
		{"+10% to all Elemental Resistances", false, []PseudoPart{pp("pseudo.pseudo_total_elemental_resistance", 30, true)}},
		{"+12% to Fire and Chaos Resistances", false, []PseudoPart{
			pp("pseudo.pseudo_total_elemental_resistance", 12, true), pp("pseudo.pseudo_total_chaos_resistance", 12, true)}},
		{"+17 to Strength", false, []PseudoPart{pp("pseudo.pseudo_total_strength", 17, true), pp("pseudo.pseudo_total_life", 34, false)}},
		{"+5 to all Attributes", false, []PseudoPart{
			pp("pseudo.pseudo_total_strength", 5, true), pp("pseudo.pseudo_total_dexterity", 5, true), pp("pseudo.pseudo_total_intelligence", 5, true),
			pp("pseudo.pseudo_total_life", 10, false), pp("pseudo.pseudo_total_mana", 10, false)}},
		{"+30 to maximum Life", false, []PseudoPart{pp("pseudo.pseudo_total_life", 30, true)}},
		{"+23 to maximum Energy Shield", true, nil},
		{"+23 to maximum Energy Shield", false, []PseudoPart{pp("pseudo.pseudo_total_energy_shield", 23, true)}},
		{"13% increased Rarity of Items found", false, nil},
	} {
		got := PseudoContributions(c.text, c.armour)
		for i := range got {
			got[i].Text = ""
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("PseudoContributions(%q, %v) = %v, want %v", c.text, c.armour, got, c.want)
		}
	}
	// Each part carries its total's trade text.
	got := PseudoContributions("+17 to Strength", false)
	if len(got) != 2 || got[0].Text != "+# total to Strength" || got[1].Text != "+# total maximum Life" {
		t.Errorf("texts = %+v", got)
	}
}
