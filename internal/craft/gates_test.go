package craft

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// TestWhittling is R14 on hand-made modifiers: Whittling is offered only when exactly one modifier has
// the lowest level and it is a plain one.
func TestWhittling(t *testing.T) {
	type mod struct {
		level int
		flag  string
	}
	placed := func(ms ...mod) []htc.Placed {
		var out []htc.Placed
		for _, m := range ms {
			out = append(out, htc.Placed{ItemLevel: m.level, Desecrated: m.flag == "desecrated", Fractured: m.flag == "fractured", Crafted: m.flag == "crafted"})
		}
		return out
	}
	for _, tc := range []struct {
		mods []htc.Placed
		want Blocked
		ok   bool
	}{
		{placed(mod{33, ""}, mod{29, ""}, mod{38, ""}, mod{51, ""}), Blocked{}, true},
		{placed(mod{75, ""}, mod{70, ""}, mod{29, ""}, mod{37, ""}, mod{71, ""}, mod{24, "desecrated"}), Blocked{ID: WhittlingLowest, What: "desecrated"}, false},
		{placed(mod{20, ""}, mod{20, ""}, mod{40, ""}), Blocked{ID: WhittlingTied}, false},
		{placed(mod{10, "fractured"}, mod{29, ""}, mod{33, ""}), Blocked{ID: WhittlingLowest, What: "fractured"}, false},
		{placed(mod{12, "crafted"}, mod{29, ""}), Blocked{ID: WhittlingLowest, What: "crafted"}, false},
	} {
		b, ok := whittling(tc.mods)
		if b != tc.want || ok != tc.ok {
			t.Errorf("whittling(%+v) = %+v, %v; want %+v, %v", tc.mods, b, ok, tc.want, tc.ok)
		}
	}
}

// Basic materials stop at 64. Greater and Perfect grades remain available.
func TestMaterials(t *testing.T) {
	m := func(name string, floor int) Material { return Material{Name: name, Floor: floor} }
	for _, tc := range []struct {
		category string
		level    int
		want     []Material
		block    Blocked
		ok       bool
	}{
		{"Rings", 51, []Material{m("Vermilion Gold", 0), m("Auric Gold", 35), m("Eternal Gold", 50)}, Blocked{}, true},
		{"Rings", 75, []Material{m("Auric Gold", 35), m("Eternal Gold", 50)}, Blocked{}, true},
		{"Amulets", 64, []Material{m("Vermilion Gold", 0), m("Auric Gold", 35), m("Eternal Gold", 50)}, Blocked{}, true},
		{"Belts", 60, []Material{m("Scarlet Hide", 0), m("Incurable Hide", 35), m("Undying Hide", 50)}, Blocked{}, true},
		{"Body_Armours", 80, []Material{m("Incurable Hide", 35), m("Undying Hide", 50)}, Blocked{}, true},
		{"Body_Armours", 34, []Material{m("Scarlet Hide", 0)}, Blocked{}, true},
		{"Body_Armours", 35, []Material{m("Scarlet Hide", 0), m("Incurable Hide", 35)}, Blocked{}, true},
		{"Bows", 64, []Material{m("Crimson Iron", 0), m("Sanguine Iron", 35), m("Sovereign Iron", 50)}, Blocked{}, true},
		{"Bows", 65, []Material{m("Sanguine Iron", 35), m("Sovereign Iron", 50)}, Blocked{}, true},
		{"Quivers", 82, []Material{m("Sanguine Iron", 35), m("Sovereign Iron", 50)}, Blocked{}, true},
		{"Tablets", 70, nil, Blocked{}, false},
		{"", 70, nil, Blocked{}, false},
	} {
		mats, b, ok := materials(tc.category, tc.level)
		if !slices.Equal(mats, tc.want) || b != tc.block || ok != tc.ok {
			t.Errorf("materials(%q, %d) = %+v, %+v, %v; want %+v, %+v, %v", tc.category, tc.level, mats, b, ok, tc.want, tc.block, tc.ok)
		}
	}
}

// Uniques and jewels can have finishing options without an engine roll table.
func TestOffered(t *testing.T) {
	dir := filepath.Join("..", "parser", "testdata", "clipboard", "game")
	for _, tc := range []struct {
		file string
		want bool
	}{
		{"gear_Dire_Nail.txt", true},
		{"gear_Abundant_Gargantuan_Life_Flask_of_the_Endless.txt", true}, // magic equipment
		{"cur_Exalted_Orb.txt", false},
		{"map_Waystone__Tier_1_.txt", false},
		{"gear_Shattering_Waystone__Tier_6__of_Shocking.txt", false},
		{"mk_jewel_Hypnotic_Stone__969e9e5d.txt", true},
		{"mk_uniq_Kaom_s_Heart__704de93d.txt", true},
		{"sock_Glacial_Rune.txt", false},
		{"ess_Essence_of_the_Mind.txt", false},
		{"ritual_Omen_of_Dextral_Exaltation.txt", false},
	} {
		b, err := os.ReadFile(filepath.Join(dir, tc.file))
		if err != nil {
			t.Fatal(err)
		}
		p, err := parser.Parse(string(b))
		if err != nil {
			t.Fatalf("%s: %v", tc.file, err)
		}
		if got := Offered(p); got != tc.want {
			t.Errorf("Offered(%s) = %v, want %v (class %q, rarity %q)", tc.file, got, tc.want, p.Class, p.Rarity)
		}
	}
	if Offered(nil) {
		t.Error("Offered(nil) = true")
	}
}
