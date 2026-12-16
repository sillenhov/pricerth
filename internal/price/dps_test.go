package price

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// ---- a weapon's DPS is worth far more than the model said ----

// weaponAt is a rare weapon summary with Total DPS dps.
func weaponAt(dps float64) *ItemSummary {
	return &ItemSummary{Rarity: "Rare", Props: []ItemProp{{"Attacks per Second", 1.2}, {PropTotalDPS, dps}}}
}

// Spec 9.9: a weapon's price follows about the tenth power of its DPS. The
// DPS key is worth DPSUnits = 16 and compares by log ratio, DPSUnits ×
// ln(theirs / mine): a deficit when negative, a surplus when positive. A
// listing with 2 % less DPS is no longer "as good" (D ≤ EqualDeficit); one
// with 1.5 % less is.
func TestDPSKeyByLogRatio(t *testing.T) {
	if DPSUnits != 16 {
		t.Errorf("DPSUnits = %v, want 16", DPSUnits)
	}
	mine := weaponAt(500)
	for _, c := range []struct {
		ratio, d, p float64
		asGood      bool
	}{
		{0.95, 0.821, 0, false},
		{0.90, 1.686, 0, false},
		{0.98, 0.323, 0, false},
		{0.985, 0.242, 0, true},
		{1.10, 0, 1.525, true},
		{1.60, 0, 7.520, true}, // not 9.6 (the linear form): ×76 at 0.25, not ×251
		{1, 0, 0, true},
	} {
		cmp := compareIn("Bows", mine, weaponAt(500*c.ratio))
		units := DPSUnits * math.Log(c.ratio)
		if math.Abs(cmp.Deficit-c.d) > 0.0005 || math.Abs(cmp.Surplus-c.p) > 0.0005 || math.Abs(cmp.Score-units) > 1e-9 {
			t.Errorf("%.3f × the DPS: D %.4f P %.4f Score %.4f, want D %.3f P %.3f (16 × ln %.3f = %.4f)", c.ratio, cmp.Deficit, cmp.Surplus, cmp.Score, c.d, c.p, c.ratio, units)
		}
		if asGood := cmp.Deficit <= EqualDeficit+unitEpsilon; asGood != c.asGood {
			t.Errorf("%.3f × the DPS: as good %v (D %.4f, EqualDeficit %v)", c.ratio, asGood, cmp.Deficit, EqualDeficit)
		}
	}
	// A listing without a DPS lacks the key whole, as before.
	if cmp := compareIn("Bows", mine, &ItemSummary{Rarity: "Rare"}); math.Abs(cmp.Deficit-DPSUnits) > 1e-9 || cmp.Surplus != 0 {
		t.Errorf("no DPS: D %v P %v, want D %v", cmp.Deficit, cmp.Surplus, DPSUnits)
	}
	// The other keys keep the ratio clamp: 80 % of a 1-unit life key.
	if cmp := Compare(rare(lifeMod(100)), rare(lifeMod(80))); !approx(cmp.Deficit, 0.2) {
		t.Errorf("80 %% of the life: D %v, want 0.2", cmp.Deficit)
	}
}

// scaledDamage is it with every damage property times f (its Total DPS
// times f), its lines unchanged.
func scaledDamage(it *parser.Item, f float64) *parser.Item {
	c := *it
	c.Properties = map[string]float64{}
	for name, v := range it.Properties {
		switch name {
		case "Physical Damage", "Elemental Damage", "Fire Damage", "Cold Damage", "Lightning Damage", "Chaos Damage":
			v *= f
		}
		c.Properties[name] = v
	}
	return &c
}

// Spec 9.9: Revaluer.Value compares an outcome's DPS with the item's by the same log ratio: +10
// % DPS is V0 × 10^(DPSSlope × 1.525), −45 % is V0 × 10^(DPSSlope × 16 × ln 0.55). The DPS term
// is at DPSSlope whatever the pool's slope, and the range spreads only the other units' slope,
// so an outcome that changes the DPS alone has Low = High.
func TestDPSKeyInValue(t *testing.T) {
	bow := sampleItem(t, "items1_bow_dps__00_Agony_Mark.txt")
	for _, c := range []struct{ f, du float64 }{{1.10, 1.525}, {0.55, 16 * math.Log(0.55)}} {
		rv := handRevaluer(t, bow) // one Revaluer per outcome: Value is memoised by the lines
		_, _, _, _, v0 := rv.Model()
		v := rv.Value(scaledDamage(bow, c.f))
		du := DPSUnits * math.Log(c.f) // 1.525 is it to three decimals
		want := v0 * math.Pow(10, DPSSlope*du)
		if math.Abs(du-c.du) > 0.0005 || v.Unpriced != "" || math.Abs(v.Divine/want-1) > 1e-9 || math.Abs(v.Low/want-1) > 1e-9 || math.Abs(v.High/want-1) > 1e-9 {
			t.Errorf("%.2f × the DPS: %+v, want %v = Low = High (V0 %v, Δu %.4f, %.3f)", c.f, v, want, v0, du, c.du)
		}
	}
}

// poolItem made the parser's item from the recorded summary, whose properties are at 20 %
// quality, so a weapon below quality 20 was scaled twice (and carried the summary's DPS
// properties as its own). A weapon of quality 0 dumped and loaded back: the parser's item prints
// the checked item's properties, and its summary is the checked item's.
func TestPoolItemWeaponBelowFullQuality(t *testing.T) {
	bow := parseFixture(t, "bow_plague_thunder.txt")
	if bow.Quality >= modvalue.FullQuality || bow.Properties["Physical Damage"] <= 0 {
		t.Fatalf("the fixture: quality %d, properties %v", bow.Quality, bow.Properties)
	}
	rules := modvalue.Default()
	mine := mineSummaryWith(bow, templateMatcher{}, rules)
	theirs := mineSummaryWith(bow, templateMatcher{}, rules)
	theirs.OpenSlotValue = 0
	var compared []Listing
	for i, price := range []float64{1, 1.5, 2} {
		c := compareIn(bow.Class, mine, theirs)
		compared = append(compared, Listing{ID: string(rune('a' + i)), Amount: price, Currency: "divine", Divine: price, Status: ListingUsed,
			Indexed: poolNow.Add(-6 * time.Hour), Item: theirs, Cmp: &c})
	}
	path := filepath.Join(t.TempDir(), "bow.json")
	if err := DumpPool(path, &Result{Item: bow, League: testLeague, Mine: mine, Compared: compared, EstimatedAt: poolNow}); err != nil {
		t.Fatal(err)
	}
	back := loadPoolCaseAt(t, "bow", path)
	for name, v := range bow.Properties {
		if got := back.item.Properties[name]; math.Abs(got-v) > 1e-9 {
			t.Errorf("%s: %v, the item prints %v", name, got, v)
		}
	}
	for _, name := range []string{PropPhysicalDPS, PropElementalDPS, PropTotalDPS} {
		if v, ok := back.item.Properties[name]; ok {
			t.Errorf("the parser's item has %s %v: no item prints it", name, v)
		}
	}
	got := mineSummaryWith(back.item, templateMatcher{}, rules).Props
	same := len(got) == len(mine.Props)
	for i := 0; same && i < len(got); i++ {
		same = got[i].Name == mine.Props[i].Name && math.Abs(got[i].Value-mine.Props[i].Value) <= 1e-9*math.Abs(mine.Props[i].Value)
	}
	if !same {
		t.Errorf("the parser's item's summary properties:\n%v\nthe checked item's:\n%v", got, mine.Props)
	}
}
