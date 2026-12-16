package trade

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"pricerth/internal/parser"
)

// fixtureItem parses testdata/items/<name>.txt.
func fixtureItem(t *testing.T, name string) *parser.Item {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "items", name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(b))
	if err != nil || item == nil {
		t.Fatalf("%s: %v", name, err)
	}
	return item
}

// ---- minor stats on an item searched by a property total ----

// The Maelström Weaver: two ladder stats, both minor (accuracy, leech), and
// a DPS total.
func weaverLadder(t *testing.T) *Ladder {
	t.Helper()
	l := BuildQuery(fixtureItem(t, "warstaff_maelstrom_weaver"), snapshotIndex(t), snapshotGame(t)).Ladder
	if l == nil {
		t.Fatal("no ladder")
	}
	stats := l.Stats()
	if len(stats) != 2 || !stats[0].Minor || !stats[1].Minor {
		t.Fatalf("Weaver ladder stats %+v, want two minor ones", stats)
	}
	return l
}

// HasTotals reports whether the searches carry a defence or DPS total.
func TestLadderHasTotals(t *testing.T) {
	if !weaverLadder(t).HasTotals() {
		t.Error("Weaver: no totals")
	}
	if l := BuildQuery(queryCases()[1].item, testMatcher, fakeGame{}).Ladder; l == nil || l.HasTotals() {
		t.Errorf("%s: totals %v", queryCases()[1].name, l != nil && l.HasTotals())
	}
	var nilLadder *Ladder
	if nilLadder.HasTotals() {
		t.Error("nil ladder has totals")
	}
}

// Spec section 3: with a property total the loose search keeps its first stat only if it is not
// minor; the Weaver's loose search is the keys and the DPS alone. Without a total the first stat
// stays, minor or not.
func TestLooseSkipsMinorFirstStat(t *testing.T) {
	l := weaverLadder(t)
	fs := l.Loose()
	if fs == nil || len(fs.Kept) != 0 || len(fs.Dropped) != 2 || len(fs.Search.Query.Stats) != 0 {
		t.Fatalf("Weaver loose: %+v", fs)
	}
	if got := equipmentMins(fs.Search.Query); got["dps"] == 0 {
		t.Errorf("Weaver loose: no DPS filter (%v)", got)
	}
	// A ring of minor stats only (no total): the first stays.
	E, S := parser.ModExplicit, parser.AffixSuffix
	ring := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Ruby Ring", ItemLevel: 80,
		Mods: []parser.Mod{tiered(E, S, "", 1, "+30 to Strength"), tiered(E, S, "", 2, "+25 to Dexterity")}}
	m := fakeMatcher{
		"explicit|+30 to Strength":  mtt("explicit", "stat_4080418644", "+# to Strength", 30),
		"explicit|+25 to Dexterity": mtt("explicit", "stat_3261801346", "+# to Dexterity", 25),
	}
	rl := BuildQuery(ring, m, fakeGame{}).Ladder
	if rl == nil || len(rl.Stats()) == 0 || !rl.Stats()[0].Minor || rl.HasTotals() {
		t.Fatalf("ring ladder %+v", rl)
	}
	if fs := rl.Loose(); fs == nil || len(fs.Kept) != 1 || fs.Kept[0] != rl.Stats()[0].Label {
		t.Errorf("ring loose: %+v, want its first stat", fs)
	}
}

// A search that drops every minor stat of its ladder names them
// (DroppedMinor: the player reads "minor stats"); one that keeps one of
// them, or a ladder without minor stats, names none.
func TestFallbackDroppedMinor(t *testing.T) {
	l := weaverLadder(t)
	labels := []string{l.Stats()[0].Label, l.Stats()[1].Label}
	for name, fs := range map[string]*FallbackSearch{"core": l.Subset(nil), "loose": l.Loose()} {
		if fs == nil || !slices.Equal(fs.DroppedMinor, labels) {
			t.Errorf("%s: dropped minor %v, want %v", name, fs.DroppedMinor, labels)
		}
	}
	for name, fs := range map[string]*FallbackSearch{"one kept": l.Subset([]int{0}), "near": l.Near(), "near without one": l.NearWithout([]int{1})} {
		if fs != nil && fs.DroppedMinor != nil {
			t.Errorf("%s: dropped minor %v, want none", name, fs.DroppedMinor)
		}
	}
}

// Two weapons' plans as golden files, each with its ladder: the Maelström Weaver (a quarterstaff
// of minor stats only) and Gale Thunder (a bow with a key and minor stats), recorded live, with
// the stats and game snapshots.
func TestWeaponPlanGolden(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	for _, name := range []string{"warstaff_maelstrom_weaver", "bow_gale_thunder"} {
		t.Run(name, func(t *testing.T) {
			p := BuildQuery(fixtureItem(t, name), ix, game)
			if p.Ladder == nil || !p.Ladder.HasTotals() {
				t.Fatalf("%s: ladder %+v", name, p.Ladder)
			}
			checkGolden(t, name+".json", planJSON(t, p))
			checkGolden(t, name+".ladder.json", ladderJSON(t, p.Ladder))
		})
	}
}
