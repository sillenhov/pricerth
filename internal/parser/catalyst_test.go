package parser

import "testing"

// TestParseCatalystQuality: a catalyst's quality line, "Quality (Lightning Modifiers): +20%", sets
// CatalystQuality and CatalystType and leaves Quality, which is the ordinary "Quality:" line's, alone.
// The Lightning and Attack lines are the corpus rings' (internal/htc's rings/027, 029, 030); no copy
// in the repository has a two-word type, so that row is made up to show the type is kept as printed.
func TestParseCatalystQuality(t *testing.T) {
	const head = "Item Class: Rings\nRarity: Rare\nSoul Finger\nTopaz Ring\n--------\n"
	const tail = "--------\nItem Level: 82\n--------\n+33(20-30)% to Lightning Resistance (implicit)\n"
	for _, tc := range []struct {
		name, props  string
		quality      int
		catalyst     int
		catalystType string
	}{
		{"lightning", "Quality (Lightning Modifiers): +20% (augmented)\n", 0, 20, "Lightning"},
		{"attack", "Quality (Attack Modifiers): +20% (augmented)\n", 0, 20, "Attack"},
		{"two words", "Quality (Energy Shield Modifiers): +7% (augmented)\n", 0, 7, "Energy Shield"},
		{"ordinary quality", "Quality: +20% (augmented)\n", 20, 0, ""},
		{"no quality", "Requires: Level 60\n", 0, 0, ""},
	} {
		it, err := Parse(head + tc.props + tail)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if it.Quality != tc.quality || it.CatalystQuality != tc.catalyst || it.CatalystType != tc.catalystType {
			t.Errorf("%s: Quality %d, CatalystQuality %d, CatalystType %q; want %d, %d, %q",
				tc.name, it.Quality, it.CatalystQuality, it.CatalystType, tc.quality, tc.catalyst, tc.catalystType)
		}
	}
}
