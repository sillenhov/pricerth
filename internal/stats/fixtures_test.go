package stats

import (
	"os"
	"path/filepath"
	"testing"

	"pricerth/internal/parser"
)

// TestFixtureModsMatch parses every clipboard fixture and matches all of its
// mods, so parser and matcher are checked together on real 1.0 item text.
// Unmatched mods are logged; the known ones are listed in knownUnmatched.
func TestFixtureModsMatch(t *testing.T) {
	ix := snapshotIndex(t)
	files, err := filepath.Glob("../parser/testdata/clipboard/*/*.txt")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	total, hits := 0, 0
	for _, f := range files {
		if filepath.Base(f) == "THIRD_PARTY_NOTICES.txt" {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		it, err := parser.Parse(string(b))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, m := range it.Mods {
			total++
			if _, ok := ix.Match(m); ok {
				hits++
				continue
			}
			if !knownUnmatched[m.Text] {
				t.Errorf("%s: no stat for %s mod %q", filepath.Base(f), m.Type, m.Text)
			}
		}
	}
	t.Logf("fixture mods matched: %d/%d", hits, total)
}

// knownUnmatched are fixture mods with no trade stat in today's snapshot
// (checked by searching the snapshot for their words).
var knownUnmatched = map[string]bool{
	// Pre-1.0 wording in third-party fixtures; 1.0 reworded the stat.
	"+26% to Monster Critical Damage Bonus":                              true, // now "Monsters have #% Critical Damage Bonus"
	"+30% to Monster Critical Damage Bonus":                              true,
	"51% increased Charges":                                              true, // now "#% increased Charges gained" / "per use"
	"Allies in your Presence deal 9 to 13 additional Attack Fire Damage": true, // now "... # to # added Attack Fire Damage"
	"35% chance to Pierce an Enemy":                                      true, // now "#% Surpassing chance to Pierce a target"
	"33% increased number of Magic Monsters":                             true, // now "Map has #% increased Magic Monsters"
	"25% increased number of Rare Monsters":                              true,
	// Not searchable on the trade site.
	"-9% to amount of Damage Prevented by Deflection": true,
	"Forged by the Passion of Aldur":                  true,
	// Skills every item of the base grants, printed without a level; only
	// "Grants Skill: Level # Raise Shield" exists, and no Spear Throw stat.
	"Grants Skill: Raise Shield": true,
	"Grants Skill: Parry":        true,
	"Grants Skill: Spear Throw":  true,
}

// TestFixtureLocalWeaponStats pins the stat ids of a weapon's own accuracy,
// attack speed and physical damage lines in parsed fixtures, so the "(Local)"
// to weapon path is checked end to end, not only by the answer keys. The ids
// are the ones live 1.0 weapon listings carry (answer_key_weapons_jewels.json);
// the ring line is the global control.
func TestFixtureLocalWeaponStats(t *testing.T) {
	ix := snapshotIndex(t)
	tests := []struct{ file, text, want string }{
		{"game/mk_bow_Steady_Gemini_Bow_of_the_Vampire__c6721a8d.txt", "+224 to Accuracy Rating", "explicit.stat_691932474"},
		{"thirdparty/ee2_Dragon_Core_8e7022e8.txt", "+175 to Accuracy Rating", "explicit.stat_691932474"},
		{"thirdparty/ee2_Dragon_Core_8e7022e8.txt", "25% increased Attack Speed", "fractured.stat_210067635"},
		{"thirdparty/ee2_Dragon_Core_8e7022e8.txt", "173% increased Physical Damage", "explicit.stat_1509134228"},
		{"thirdparty/ee2_Dragon_Core_8e7022e8.txt", "36% increased Physical Damage", "rune.stat_1509134228"},
		{"thirdparty/ee2_Dragon_Core_8e7022e8.txt", "Adds 54 to 94 Physical Damage", "desecrated.stat_1940865751"},
		{"thirdparty/ee2_Oblivion_Branch_cd2499c5.txt", "15% increased Attack Speed", "explicit.stat_210067635"},
		{"game/gear_Golem_Grip.txt", "+59 to Accuracy Rating", "explicit.stat_803737631"},
	}
	for _, tt := range tests {
		b, err := os.ReadFile("../parser/testdata/clipboard/" + tt.file)
		if err != nil {
			t.Fatal(err)
		}
		it, err := parser.Parse(string(b))
		if err != nil {
			t.Fatalf("%s: %v", tt.file, err)
		}
		found := false
		for _, m := range it.Mods {
			if m.Text != tt.text {
				continue
			}
			found = true
			if got, ok := ix.Match(m); !ok || got.ID != tt.want {
				t.Errorf("%s (%s): %q matched %q, want %q", tt.file, it.Class, tt.text, got.ID, tt.want)
			}
		}
		if !found {
			t.Errorf("%s: no mod %q", tt.file, tt.text)
		}
	}
}
