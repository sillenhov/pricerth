package price

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// ---- two slopes on a weapon's pool ----

// lawBow is a rare bow summary with Total DPS dps, a tier-1 accuracy line
// and, when extra is a tier ("P1" … "P6"), a normal critical line of that
// tier (its value units: the tier's factor).
func lawBow(dps float64, extra string) *ItemSummary {
	s := weaponAt(dps)
	s.Mods = []ItemMod{t1("stat_803737631", "+100 to Accuracy Rating", 100)}
	if extra != "" {
		s.Mods = append(s.Mods, vm("explicit", "explicit.stat_587431675", "+30% to Critical Hit Chance", 30, extra, modvalue.Normal))
	}
	return s
}

// lawValue is the true value of the user's item of the synthetic pools.
const lawValue = 10.0

// lawPool is a synthetic pool of bows for the user's lawBow(500, "") (with a
// minor leech line no listing has when floor: a deficit every listing
// shares, so that none is as good and the cap hides nothing): a listing at
// each DPS with each extra, its ask lawValue × r^power × 10^(bMod ×
// (its extra units − the floor's)), r its DPS over 500.
func lawPool(dpss []float64, extras []string, power, bMod float64, floor bool) (*ItemSummary, []Listing) {
	mine := lawBow(500, "")
	if floor {
		mine.Mods = append(mine.Mods, vm("explicit", "explicit.stat_669069897", "Leeches 7% of Physical Damage as Mana", 7, "S1", modvalue.Minor))
	}
	lack := profileOf(mine, "Bows")["stat_669069897"].Units
	var out []Listing
	for _, d := range dpss {
		for _, x := range extras {
			th := lawBow(d, x)
			extra := profileOf(th, "Bows")["stat_587431675"].Units
			ask := lawValue * math.Pow(d/500, power) * math.Pow(10, bMod*(extra-lack))
			c := compareIn("Bows", mine, th)
			out = append(out, Listing{ID: fmt.Sprint(len(out)), Amount: ask, Currency: "divine", Divine: ask, Status: ListingUsed,
				Indexed: poolNow.Add(-6 * 3600e9), Item: th, Cmp: &c})
		}
	}
	return mine, out
}

func steps(from, to, step float64) []float64 {
	var out []float64
	for d := from; d <= to+1e-9; d += step {
		out = append(out, d)
	}
	return out
}

var lawExtras = []string{"", "P6", "P4", "P2", "P1"}

// The DPS key's units are priced at DPSSlope (16 × 0.25 × ln 10 = the
// power 9.2), the other units at the slope fitted on the asks net of the
// DPS term. A pool whose asks follow the tenth power of DPS is priced within
// 3 % for an item in its middle and at its top, whatever the mods' slope,
// and the fitted slope is the mods' (before: 0 to 0.39, the estimate up to
// 18 % low).
func TestTwoSlopesTenthPowerPools(t *testing.T) {
	if DPSSlope != 0.25 {
		t.Fatalf("DPSSlope = %v, want 0.25", DPSSlope)
	}
	for _, pool := range []struct {
		name string
		dpss []float64
	}{{"middle 450–550", steps(450, 550, 10)}, {"top 455–500", steps(455, 500, 5)}, {"cheapest first 476–530", []float64{476, 478, 480, 483, 485, 488, 490, 493, 495, 498, 500, 505, 510, 520, 530}}} {
		for _, bMod := range []float64{0, 0.095, 0.25, 0.39} {
			_, ls := lawPool(pool.dpss, lawExtras, 10, bMod, true)
			e := estimatePoolWith(ls, "Bows", poolNow, defaultParams())
			if math.Abs(e.Value/lawValue-1) > 0.03 {
				t.Errorf("%s, mods' slope %.3f: %.3f (%+.1f %%), want %v within 3 %%", pool.name, bMod, e.Value, (e.Value/lawValue-1)*100, lawValue)
			}
			if !e.Fitted || math.Abs(e.Slope-bMod) > 0.01 {
				t.Errorf("%s: fitted slope %.4f (fitted %v), want the mods' %.3f", pool.name, e.Slope, e.Fitted, bMod)
			}
		}
	}
}

// The ±MaxCorrection bound applies to the non-DPS part only: a pool on the DPSSlope law whose
// closest listing is 10 % weaker in DPS (or 9 % stronger) and equal otherwise is priced within 5
// % of the law (with the bound on DPS: 36 % low, 22 % high).
func TestTwoSlopesBoundNotOnDPS(t *testing.T) {
	power := DPSSlope * DPSUnits * math.Ln10 // 9.21
	for _, dpss := range [][]float64{{430, 435, 440, 445, 450}, {450, 453, 456, 460}, {545, 550, 560, 570, 580}} {
		_, ls := lawPool(dpss, []string{"P4"}, power, 0.25, false)
		e := estimatePoolWith(ls, "Bows", poolNow, defaultParams())
		if e.Value <= 0 || math.Abs(e.Value/lawValue-1) > 0.05 {
			t.Errorf("DPS %v: %.3f (%+.1f %%), want %v within 5 %%", dpss, e.Value, (e.Value/lawValue-1)*100, lawValue)
		}
	}
}

// On a weapon's pool a listing without DPS is left out of the fit: a
// thousand-fold ask on one does not move the fitted slope.
func TestTwoSlopesFitWithoutNoDPS(t *testing.T) {
	mine, ls := lawPool(steps(450, 550, 10), lawExtras, 10, 0.095, true)
	base := estimatePoolWith(slices.Clone(ls), "Bows", poolNow, defaultParams())
	bare := lawBow(0, "P1")
	bare.Props = []ItemProp{{"Attacks per Second", 1.2}}
	c := compareIn("Bows", mine, bare)
	if !c.FixedDPS || !c.NoDPS || math.Abs(c.DPSTerm+DPSUnits) > 1e-12 {
		t.Fatalf("a listing without DPS: fixed %v, none %v, term %v; want −%v", c.FixedDPS, c.NoDPS, c.DPSTerm, DPSUnits)
	}
	with := append(slices.Clone(ls), Listing{ID: "bare", Amount: 1000, Currency: "divine", Divine: 1000, Status: ListingUsed,
		Indexed: poolNow.Add(-6 * 3600e9), Item: bare, Cmp: &c})
	if e := estimatePoolWith(with, "Bows", poolNow, defaultParams()); e.Slope != base.Slope {
		t.Errorf("fitted slope %v with a listing without DPS, %v without it", e.Slope, base.Slope)
	}
}

// The comparison carries the DPS key's signed share of Surplus − Deficit
// for a non-unique weapon (the term the fixed slope prices); none for
// other items.
func TestComparisonDPSTerm(t *testing.T) {
	c := compareIn("Bows", lawBow(500, ""), lawBow(550, "P1"))
	if !c.FixedDPS || c.NoDPS || math.Abs(c.DPSTerm-DPSUnits*math.Log(1.1)) > 1e-12 {
		t.Errorf("bow 550 against 500: fixed %v, none %v, term %v; want %v", c.FixedDPS, c.NoDPS, c.DPSTerm, DPSUnits*math.Log(1.1))
	}
	if c := Compare(rare(lifeMod(100)), rare(lifeMod(80))); c.FixedDPS || c.DPSTerm != 0 {
		t.Errorf("a ring: fixed %v, term %v", c.FixedDPS, c.DPSTerm)
	}
}

// weaponPoolCase is the Revaluer and the item of a recorded weapon pool.
func weaponPoolCase(t *testing.T, name string) poolCase {
	t.Helper()
	return loadPoolCaseAt(t, name, filepath.Join("testdata", "weapon_pools", name+".pool.json"))
}

// Revaluer.Value: V(h) = V0 × 10^(DPSSlope × Δu_dps + b × Δu_other).
// +10 % and +30 % DPS read ×2.41 and ×11.2 (the power 9.2) whatever the
// pool's slope b, and the range is the value itself (Low and High scale the
// non-DPS part only). Bramble Song's pool fitted 0: b is 0.15, and +30 %
// DPS read ×4.3 before.
func TestTwoSlopesValue(t *testing.T) {
	for _, c := range []struct{ f, want float64 }{{1.10, 2.406}, {1.30, 11.21}} {
		pc := weaponPoolCase(t, "warstaff_650__01_Bramble_Song")
		b, _, _, _, v0 := pc.rv.Model()
		if math.Abs(b-DPSSlope) < 0.05 {
			t.Fatalf("the pool's b %v is too close to DPSSlope to tell", b)
		}
		v := pc.rv.Value(scaledDamage(pc.item, c.f))
		want := v0 * math.Pow(10, DPSSlope*DPSUnits*math.Log(c.f))
		if v.Unpriced != "" || math.Abs(v.Divine/want-1) > 1e-9 || math.Abs(v.Divine/v0-c.want) > 0.01 ||
			math.Abs(v.Low/v.Divine-1) > 1e-9 || math.Abs(v.High/v.Divine-1) > 1e-9 {
			t.Errorf("%.2f × the DPS: %+v, want %.6g = %.3f × V0 (b %v), Low = High = it", c.f, v, want, want/v0, b)
		}
	}
	// A line removed as well: its units at b, the range on them only.
	pc := weaponPoolCase(t, "warstaff_650__01_Bramble_Song")
	b, _, _, _, v0 := pc.rv.Model()
	at := slices.IndexFunc(pc.item.Mods, func(m parser.Mod) bool { return m.Text == "Gain 45 Life per enemy killed" })
	if at < 0 {
		t.Fatal("no life-on-kill line")
	}
	h := scaledDamage(withoutMod(pc.item, at), 1.1)
	du, dps := pc.rv.unitsOver(h), DPSUnits*math.Log(1.1)
	other := du - dps
	if math.Abs(other) < 0.1 {
		t.Fatalf("Δu %v, DPS %v: the line adds no units", du, dps)
	}
	value := func(slope float64) float64 { return v0 * math.Pow(10, DPSSlope*dps+slope*other) }
	v := pc.rv.Value(h)
	lo, hi := value(b/HypSlopeSpread), value(b*HypSlopeSpread)
	if v.Unpriced != "" || math.Abs(v.Divine/value(b)-1) > 1e-9 || math.Abs(v.Low/min(lo, hi)-1) > 1e-9 || math.Abs(v.High/max(lo, hi)-1) > 1e-9 {
		t.Errorf("DPS ×1.1 without a line: %+v, want %v in %v–%v (b %v, Δu other %v)", v, value(b), min(lo, hi), max(lo, hi), b, other)
	}
}

// ---- unique weapons ----

// uniqueBow is a unique bow summary with Total DPS dps.
func uniqueBow(dps float64, extra string) *ItemSummary {
	s := lawBow(dps, extra)
	s.Rarity, s.Name = "Unique", "Widowhail"
	return s
}

// A unique weapon's DPS key keeps UniqueDPSUnits = 3 (the measurement of spec 9.9 excluded
// uniques), by the log ratio: 500 against 475 and 450 DPS reads as the linear formula (3 × the
// shortfall) within the log/linear difference. Its units are priced at the fitted slope like any
// key: the comparison has no fixed-slope DPS term.
func TestUniqueWeaponDPSKey(t *testing.T) {
	if UniqueDPSUnits != 3 {
		t.Fatalf("UniqueDPSUnits = %v, want 3", UniqueDPSUnits)
	}
	if kv := profileOf(uniqueBow(500, ""), "Bows")[dpsKey]; kv.Units != UniqueDPSUnits || kv.Amount != 500 {
		t.Errorf("unique DPS key %+v, want 500 at %v units", kv, UniqueDPSUnits)
	}
	for _, c := range []struct{ dps, old, tol float64 }{{475, 0.15, 0.005}, {450, 0.30, 0.02}} {
		cmp := compareIn("Bows", uniqueBow(500, ""), uniqueBow(c.dps, ""))
		want := UniqueDPSUnits * math.Log(500/c.dps)
		if math.Abs(cmp.Deficit-want) > 1e-12 || math.Abs(cmp.Deficit-c.old) > c.tol || cmp.Surplus != 0 || cmp.FixedDPS || cmp.DPSTerm != 0 {
			t.Errorf("unique 500 against %v: D %.4f P %.4f fixed %v term %v; want D %.4f (before round 9: %.2f)", c.dps, cmp.Deficit, cmp.Surplus, cmp.FixedDPS, cmp.DPSTerm, want, c.old)
		}
	}
	// A rare weapon keeps the 16 units (unchanged).
	if cmp := compareIn("Bows", lawBow(500, ""), lawBow(475, "")); math.Abs(cmp.Deficit-0.821) > 0.0005 || !cmp.FixedDPS {
		t.Errorf("rare 500 against 475: D %.4f fixed %v, want 0.821", cmp.Deficit, cmp.FixedDPS)
	}
}

// A unique weapon's pool is priced with one fitted slope: on a pool whose
// asks follow 10^(0.1 × (P − D)) every adjusted ask is the true value. (The
// user's item has a minor line no listing has, so that none is as good and
// caps the estimate.)
func TestUniqueWeaponOneSlope(t *testing.T) {
	mine := uniqueBow(500, "")
	mine.Mods = append(mine.Mods, vm("explicit", "explicit.stat_669069897", "Leeches 7% of Physical Damage as Mana", 7, "S1", modvalue.Minor))
	var ls []Listing
	for _, d := range steps(450, 550, 10) {
		for _, x := range []string{"", "P4", "P1"} {
			th := uniqueBow(d, x)
			c := compareIn("Bows", mine, th)
			ask := lawValue * math.Pow(10, 0.1*(c.Surplus-c.Deficit))
			ls = append(ls, Listing{ID: fmt.Sprint(len(ls)), Amount: ask, Currency: "divine", Divine: ask, Status: ListingUsed,
				Indexed: poolNow.Add(-6 * 3600e9), Item: th, Cmp: &c})
		}
	}
	e := estimatePoolWith(ls, "Bows", poolNow, defaultParams())
	if math.Abs(e.Slope-0.1) > 1e-6 || math.Abs(e.Value/lawValue-1) > 1e-6 {
		t.Errorf("unique pool: slope %v, value %v; want 0.1 and %v", e.Slope, e.Value, lawValue)
	}
}

// A user's weapon without any DPS has no DPS key; every listing with one has it as a key of its
// own (+DPSUnits, weight e^−256), and the pool gives no estimate.
func TestWeaponWithoutDPSNoEstimate(t *testing.T) {
	mine := lawBow(0, "")
	mine.Props = []ItemProp{{"Attacks per Second", 1.2}}
	if _, ok := profileOf(mine, "Bows")[dpsKey]; ok {
		t.Fatal("a weapon without DPS has a DPS key")
	}
	var ls []Listing
	for i, d := range []float64{480, 500, 520} {
		th := lawBow(d, "")
		c := compareIn("Bows", mine, th)
		if math.Abs(c.Surplus-DPSUnits) > 1e-9 || c.FixedDPS {
			t.Errorf("listing at %v DPS: P %v fixed %v, want P %v", d, c.Surplus, c.FixedDPS, DPSUnits)
		}
		ls = append(ls, Listing{ID: fmt.Sprint(i), Amount: 1, Currency: "divine", Divine: 1, Status: ListingUsed, Item: th, Cmp: &c})
	}
	if e := estimatePoolWith(ls, "Bows", poolNow, defaultParams()); e.Value != 0 {
		t.Errorf("estimate %v, want none", e.Value)
	}
}
