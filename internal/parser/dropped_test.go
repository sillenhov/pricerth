package parser

import (
	"slices"
	"testing"
)

// TestParseRecordsDroppedAdvancedLines: an advanced copy's explicit section keeps only lines under a
// header or carrying a "(rune)"-style mark; every other line is dropped, and Dropped says which.
func TestParseRecordsDroppedAdvancedLines(t *testing.T) {
	const advanced = `Item Class: Rings
Rarity: Rare
Dire Nail
Topaz Ring
--------
Item Level: 51
--------
{ Implicit Modifier — Elemental, Lightning, Resistance }
+27(20-30)% to Lightning Resistance
--------
Unrevealed Desecrated Modifier
{ Prefix Modifier "Stout" (Tier: 4) — Life }
+74(60-79) to maximum Life
--------
+10% to Fire Resistance
Can have 1 additional Crafted Modifier (rune)
`
	it, err := Parse(advanced)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Unrevealed Desecrated Modifier", "+10% to Fire Resistance"}
	if !slices.Equal(it.Dropped, want) {
		t.Errorf("Dropped = %q, want %q", it.Dropped, want)
	}

	// A plain copy keeps every line, so it drops nothing.
	const plain = `Item Class: Rings
Rarity: Rare
Dire Nail
Topaz Ring
--------
Item Level: 51
--------
+74 to maximum Life
+10% to Fire Resistance
`
	it, err = Parse(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(it.Dropped) != 0 || len(it.Mods) != 2 {
		t.Errorf("plain copy: Dropped = %q, %d mods", it.Dropped, len(it.Mods))
	}
}
