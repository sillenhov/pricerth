package price

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pricerth/internal/modvalue"
)

// ---- the five weapon pools recorded live ----

// The five pools a live run on floor listings recorded with PRICERTH_DUMP_POOL (ids hashed):
// each checked item rebuilt from its text with the game's stat index (the matching the live
// check does now), its listings as recorded. The estimate's order of magnitude and its
// confidence (two slopes, rune effects at 0, the weapon's accuracy matched as the local stat).
// ask is the floor listing's own price; est/ask is in the round-10 report. the estimate pinned
// within 10 % of its round-10 value, not its order of magnitude (which the fit on raw asks kept:
// Gale Thunder 2.99 → 3.39 times its ask, Pandemonium Strike 1.05 → 0.81).
func TestWeaponPools(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "weapon_pools", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var idx []struct {
		Pool string  `json:"pool"`
		Ask  float64 `json:"ask_divine"`
	}
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		value float64 // the estimate in divine, ±10 %
		conf  Confidence
	}{
		"bow_500__03_Gale_Thunder":          {20.93, ConfidenceLow},     // ask 7
		"bow_600__01_Pandemonium_Strike":    {31.44, ConfidenceLow},     // ask 30
		"warstaff_600__01_Bramble_Cry":      {1.80, ConfidenceLow},      // ask 1 chaos
		"warstaff_650__01_Bramble_Song":     {0.1521, ConfidenceLow},    // ask 3 chaos; 0.1868 without the bound (A2: a clearly better listing at 0.1521)
		"warstaff_650__03_Maelstr_m_Weaver": {0.1521, ConfidenceMedium}, // ask 4 chaos
	}
	if len(idx) != len(want) {
		t.Fatalf("%d pools in the index, want %d", len(idx), len(want))
	}
	matcher := snapshotStats(t)
	for _, p := range idx {
		name := strings.TrimSuffix(p.Pool, ".pool.json")
		w, ok := want[name]
		if !ok {
			t.Errorf("%s: not pinned", name)
			continue
		}
		class, _, ls := loadPool(t, filepath.Join("testdata", "weapon_pools", p.Pool))
		mine := mineSummaryWith(weaponPoolItem(t, name), matcher, modvalue.Default())
		for i := range ls {
			c := compareIn(class, mine, ls[i].Item)
			ls[i].Cmp = &c
		}
		e := estimatePoolWith(ls, class, poolNow, defaultParams())
		if math.Abs(e.Value/w.value-1) > 0.10 || e.Confidence != w.conf {
			t.Errorf("%s: estimate %.4g divine (ask %.4g), %s; want %v ±10 %%, %s", name, e.Value, p.Ask, e.Confidence, w.value, w.conf)
		}
	}
}
