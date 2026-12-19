package price

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

// ---- value units (estimator spec 2026-12-15-hard-stat-fallback-design.md §8.2, §8.3) ----

// vm is a mod of the value tests: domain, stat id, text, value, tier, role.
func vm(domain, id, text string, v float64, tier string, role modvalue.Role) ItemMod {
	return ItemMod{Text: text, Domain: domain, StatID: id, Value: v, Tier: tier, Role: role, Affix: affixOf(tier)}
}

// t1 is a tier-1 normal explicit mod: one value unit.
func t1(id, text string, v float64) ItemMod {
	return vm("explicit", "explicit."+id, text, v, "P1", modvalue.Normal)
}

func approx(a, b float64) bool { return math.Abs(a-b) <= 1e-9 }

// checkKey checks one key of a profile.
func checkKey(t *testing.T, p profile, key string, amount, units float64) {
	t.Helper()
	kv, ok := p[key]
	if !ok {
		t.Errorf("no key %q in %v", key, p)
		return
	}
	if !approx(kv.Amount, amount) || !approx(kv.Units, units) {
		t.Errorf("%s = amount %v units %v, want %v / %v", key, kv.Amount, kv.Units, amount, units)
	}
}

// The key table of spec 8.2, row by row.
func TestProfileKeys(t *testing.T) {
	ring := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		t1("stat_1671376347", "+24% to Lightning Resistance", 24),
		t1("stat_2901986750", "+10% to all Elemental Resistances", 10),
		t1("stat_378817135", "+12% to Fire and Chaos Resistances", 12),
		t1("stat_4080418644", "+17 to Strength", 17),
	}}
	p := profileOf(ring, "Rings")
	checkKey(t, p, "eleres", 66, 2.5)
	checkKey(t, p, "chaosres", 12, 0.5)
	checkKey(t, p, "str", 17, 1)
	checkKey(t, p, "life", 34, 0)

	for _, c := range []struct {
		text string
		want map[string][2]float64 // key → amount, units
	}{
		{"+20% to Chaos Resistance", map[string][2]float64{"chaosres": {20, 1}}},
		{"+80 to maximum Life", map[string][2]float64{"life": {80, 1}}},
		{"+60 to maximum Mana", map[string][2]float64{"mana": {60, 1}}},
		{"+25 to Intelligence", map[string][2]float64{"int": {25, 1}, "mana": {50, 0}}},
		{"+25 to Dexterity", map[string][2]float64{"dex": {25, 1}}},
		{"+9 to all Attributes", map[string][2]float64{"str": {9, 1.0 / 3}, "dex": {9, 1.0 / 3}, "int": {9, 1.0 / 3}, "life": {18, 0}, "mana": {18, 0}}},
		{"27% increased Rarity of Items found", map[string][2]float64{"stat_3917489142": {27, 1}}},
	} {
		p := profileOf(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{t1("stat_3917489142", c.text, numbersIn(c.text)[0])}}, "Rings")
		if len(p) != len(c.want) {
			t.Errorf("%q: profile %v, want keys %v", c.text, p, c.want)
		}
		for k, w := range c.want {
			checkKey(t, p, k, w[0], w[1])
		}
	}
}

// Units = role weight × tier factor; trash, a pending Forgemark line and a
// mod without a stat id give no key.
func TestProfileUnits(t *testing.T) {
	for _, c := range []struct {
		tier  string
		role  modvalue.Role
		units float64
	}{
		{"P1", modvalue.Normal, 1.0},
		{"S2", modvalue.Normal, 0.85},
		{"P5", modvalue.Normal, 0.45},
		{"S8", modvalue.Normal, 0.15},
		{"P11", modvalue.Normal, 0.15},
		{"", modvalue.Normal, 0.4},
		{"P1", modvalue.Valuable, 1.5},
		{"S2", modvalue.Key, 1.7},
		{"P3", modvalue.Minor, 0.35},
	} {
		p := profileOf(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{vm("explicit", "explicit.stat_1", "+50 to Spirit", 50, c.tier, c.role)}}, "Amulets")
		checkKey(t, p, "stat_1", 50, c.units)
	}
	for _, m := range []ItemMod{
		vm("explicit", "explicit.stat_lr", "20% increased Light Radius", 20, "P1", modvalue.Trash),
		vm("explicit", "explicit.forgemarked|2", "Greater Forgemark", 0, "S1", modvalue.Normal),
		vm("explicit", "", "+50 to Something Unknown", 50, "P1", modvalue.Normal),
	} {
		if p := profileOf(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{m}}, "Amulets"); len(p) != 0 {
			t.Errorf("%q: profile %v, want none", m.Text, p)
		}
	}
}

// Lines of one stat share a key whatever their domain, and add up.
func TestProfileSharedKey(t *testing.T) {
	p := profileOf(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		vm("implicit", "implicit.stat_3917489142", "8% increased Rarity of Items found", 8, "", modvalue.Valuable),
		vm("explicit", "explicit.stat_3917489142", "14% increased Rarity of Items found", 14, "P2", modvalue.Valuable),
		vm("desecrated", "desecrated.stat_3917489142", "13% increased Rarity of Items found", 13, "S2", modvalue.Valuable),
	}}, "Rings")
	checkKey(t, p, "stat_3917489142", 35, 1.5*(0.4+0.85+0.85))
	if kv := p["stat_3917489142"]; kv.Role != modvalue.Valuable || kv.Label != "8% increased Rarity of Items found" {
		t.Errorf("rarity key = %+v", kv)
	}
}

// Armour: each defence is a key at 20 % quality, sharing DefenceUnits; the
// local defence mods are left out.
func TestProfileArmour(t *testing.T) {
	m := fakeMatcher{
		"+83 to maximum Energy Shield": {ID: "explicit.stat_3489782002", Category: "explicit", Value: 83},
		"109% increased Energy Shield": {ID: "explicit.stat_4015621042", Category: "explicit", Value: 109},
		"+30 to maximum Life":          {ID: "explicit.stat_3299347043", Category: "explicit", Value: 30},
	}
	item := &parser.Item{Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, Name: "Doom Shell", BaseType: "Silk Robe", Quality: 10,
		Properties: map[string]float64{"Energy Shield": 100},
		Mods: []parser.Mod{
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 2, Text: "+83 to maximum Energy Shield"},
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "109% increased Energy Shield"},
			{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "+30 to maximum Life"},
		}}
	p := profileOf(mineSummaryWith(item, m, nil), item.Class)
	checkKey(t, p, "def:Energy Shield", 109, DefenceUnits) // 100 × 120 / 110, rounded
	checkKey(t, p, "life", 30, 1)
	if len(p) != 3 { // and the open slots
		t.Errorf("profile = %v", p)
	}

	two := &ItemSummary{Rarity: "Rare", Props: []ItemProp{{"Armour", 300}, {"Evasion Rating", 250}}}
	p = profileOf(two, "Boots")
	checkKey(t, p, "def:Armour", 300, 1)
	checkKey(t, p, "def:Evasion Rating", 250, 1)
}

// Weapons: total DPS is a key of DPSUnits; local damage and attack speed
// mods are left out.
func TestProfileWeapon(t *testing.T) {
	bow := &ItemSummary{Rarity: "Rare",
		Props: []ItemProp{{"Physical Damage", 50}, {"Attacks per Second", 1.2}, {PropPhysicalDPS, 60}, {PropTotalDPS, 200}},
		Mods: []ItemMod{
			t1("stat_709508406", "Adds 10 to 20 Fire Damage", 15),
			t1("stat_1509134228", "20% increased Physical Damage", 20),
			t1("stat_210067635", "10% increased Attack Speed", 10),
			t1("stat_803737631", "+50 to Accuracy Rating", 50),
		}}
	p := profileOf(bow, "Bows")
	checkKey(t, p, "dps", 200, DPSUnits)
	checkKey(t, p, "stat_803737631", 50, 1)
	if len(p) != 2 {
		t.Errorf("profile = %v", p)
	}
}

var _ stats.Matcher = fakeMatcher{}

// lifeMod is a tier-1 "+v to maximum Life".
func lifeMod(v float64) ItemMod {
	return t1("stat_3299347043", "+"+strconv.FormatFloat(v, 'f', -1, 64)+" to maximum Life", v)
}

// rare is a rare item summary with mods.
func rare(mods ...ItemMod) *ItemSummary { return &ItemSummary{Rarity: "Rare", Mods: mods} }

// D, P, Score and Match of a listing against the user's item (spec 8.3).
func TestValueComparison(t *testing.T) {
	for _, c := range []struct {
		name         string
		mine, theirs *ItemSummary
		d, p, match  float64
	}{
		{"lacks a 1-unit key", rare(lifeMod(100)), rare(), 1, 0, 0},
		{"80 % of it", rare(lifeMod(100)), rare(lifeMod(80)), 0.2, 0, 0.8},
		{"150 % of it", rare(lifeMod(100)), rare(lifeMod(150)), 0, 0.5, 1},
		{"400 % of it: clamped", rare(lifeMod(100)), rare(lifeMod(400)), 0, 1, 1},
		{"61 % of the units", rare(lifeMod(100)), rare(lifeMod(61)), 0.39, 0, 0.61},
		{"a key only theirs has", rare(lifeMod(100)),
			rare(lifeMod(100), vm("explicit", "explicit.stat_3981240776", "+30 to Spirit", 30, "S2", modvalue.Normal)), 0, 0.85, 1},
		{"no units of yours", rare(), rare(lifeMod(50)), 0, 1, 1},
	} {
		cmp := Compare(c.mine, c.theirs)
		if !approx(cmp.Deficit, c.d) || !approx(cmp.Surplus, c.p) || !approx(cmp.Score, c.p-c.d) || !approx(cmp.Match, c.match) {
			t.Errorf("%s: D %v P %v Score %v Match %v, want %v %v %v %v", c.name, cmp.Deficit, cmp.Surplus, cmp.Score, cmp.Match, c.d, c.p, c.p-c.d, c.match)
		}
	}
	// Open slots, both known: slot × (theirs − mine).
	mine, theirs := rare(lifeMod(100)), rare(lifeMod(100))
	mine.SlotsKnown, mine.OpenPrefixes, mine.OpenSlotValue = true, 1, 0.5
	theirs.SlotsKnown = true
	if cmp := Compare(mine, theirs); !approx(cmp.Deficit, 0.5) || cmp.Surplus != 0 {
		t.Errorf("open slots: %+v", cmp)
	}
	theirs.SlotsKnown = false
	if cmp := Compare(mine, theirs); cmp.Deficit != 0 {
		t.Errorf("unknown slots: %+v", cmp)
	}
}

// "Reduced" lines: on a rare the larger reduction is the stronger roll; on a
// unique the sign is kept; "increased" and "reduced" lines of one stat merge
// to the net value, worded as the larger line.
func TestValueReducedLines(t *testing.T) {
	bleed := func(v float64, rarity string) *ItemSummary {
		text := strconv.FormatFloat(-v, 'f', -1, 64) + "% reduced Duration of Bleeding on You"
		return &ItemSummary{Rarity: rarity, Mods: []ItemMod{t1("stat_1692879867", text, v)}}
	}
	c := Compare(bleed(-30, "Rare"), bleed(-40, "Rare"))
	if c.Mods[0].Kind != DiffBetter || c.Deficit != 0 || !approx(c.Surplus, 40.0/30-1) {
		t.Errorf("rare: %+v", c)
	}
	c = Compare(bleed(-30, "Unique"), bleed(-40, "Unique"))
	if c.Mods[0].Kind != DiffWorse {
		t.Errorf("unique: %+v", c.Mods[0])
	}

	mixed := rare(t1("stat_x", "30% increased Projectile Speed", 30), t1("stat_x", "40% reduced Projectile Speed", -40))
	c = Compare(mixed, rare(t1("stat_x", "20% reduced Projectile Speed", -20)))
	if len(c.Mods) != 1 || c.Mods[0].Mine.Text != "10% reduced Projectile Speed" || c.Mods[0].Mine.Value != -10 || c.Mods[0].Kind != DiffBetter {
		t.Errorf("merged: %+v", c.Mods)
	}
}

// A pending Forgemark placeholder is in no row and costs nothing.
func TestValueForgemarkPlaceholder(t *testing.T) {
	mine := rare(lifeMod(100), vm("explicit", "explicit.forgemarked|2", "Greater Forgemark", 0, "S1", modvalue.Normal))
	c := Compare(mine, rare(lifeMod(100)))
	if len(c.Mods) != 1 || c.Missing != 0 || c.Deficit != 0 || c.Surplus != 0 || c.Match != 1 {
		t.Errorf("comparison = %+v", c)
	}
}

func TestStanding(t *testing.T) {
	for _, c := range []struct {
		d, p float64
		want Standing
	}{
		{0.5, 0, StandingSame},
		{0.51, 0, StandingClose},
		{1.25, 0, StandingClose},
		{1.26, 0, StandingWorse},
		{0.2, 0.7, StandingBetter},
		{0.5, 0.9, StandingSame},
		{0, 0, StandingSame},
	} {
		if got := standingOf(Comparison{Deficit: c.d, Surplus: c.p}); got != c.want {
			t.Errorf("D %v P %v: %q, want %q", c.d, c.p, got, c.want)
		}
	}
}

func TestGap(t *testing.T) {
	fire := func(v float64) ItemMod {
		return t1("stat_3372524247", "+"+strconv.FormatFloat(v, 'f', -1, 64)+"% to Fire Resistance", v)
	}
	spirit := vm("explicit", "explicit.stat_3981240776", "+31 to Spirit", 31, "S2", modvalue.Normal)
	long := t1("stat_long", "40% increased Damage with Bow Skills while you have a Totem", 40)
	slots := func(s *ItemSummary, open int) *ItemSummary {
		s.SlotsKnown, s.OpenSuffixes = true, open
		return s
	}
	for _, c := range []struct {
		name         string
		mine, theirs *ItemSummary
		want         string
	}{
		{"absent", rare(lifeMod(100), fire(30)), rare(lifeMod(100)), "no resistances"},
		{"lower", rare(lifeMod(100), fire(30)), rare(lifeMod(62), fire(30)), "−38 life"},
		{"higher", rare(lifeMod(100), fire(30)), rare(lifeMod(123), fire(30)), "+23 life"},
		{"percent", rare(lifeMod(100), fire(30)), rare(lifeMod(100), fire(19)), "−11% resistances"},
		{"only theirs", rare(lifeMod(100)), rare(lifeMod(100), spirit), "+31 spirit"},
		{"open slots", slots(rare(lifeMod(100)), 1), slots(rare(lifeMod(100)), 0), "1 fewer open slot"},
		{"two open slots", slots(rare(lifeMod(100)), 0), slots(rare(lifeMod(100)), 2), "2 more open slots"},
		{"same", rare(lifeMod(100), fire(30)), rare(lifeMod(100), fire(30)), "same stats"},
		{"long name", rare(lifeMod(100)), rare(lifeMod(100), long), "+40% damage with bow skills…"},
	} {
		pm, pt := profileOf(c.mine, "Rings"), profileOf(c.theirs, "Rings")
		got := gapOf(pm, pt, Compare(c.mine, c.theirs))
		if got != c.want || utf8.RuneCountInString(got) > 28 {
			t.Errorf("%s: gap %q, want %q", c.name, got, c.want)
		}
	}
}

// unknownTierFactor is the tier factor of a mod without a tier.
var unknownTierFactor = modvalue.TierFactor(0)

// A stat line without a number (e.g. an Unset Ring's implicit) has amount 1 on both sides.
func TestValueLineWithoutNumber(t *testing.T) {
	slot := vm("implicit", "implicit.stat_skill_slot", "Grants 1 additional Skill Slot", 0, "", modvalue.Normal)
	spirit := vm("explicit", "explicit.stat_3981240776", "+31 to Spirit", 31, "S2", modvalue.Normal)
	u := unknownTierFactor
	for _, c := range []struct {
		name         string
		mine, theirs *ItemSummary
		d, p, match  float64
		gap          string
	}{
		{"both", rare(slot, spirit), rare(slot, spirit), 0, 0, 1, "same stats"},
		{"only the listing", rare(spirit), rare(slot, spirit), 0, u, 1, fitGap("has grants additional skill slot")},
		{"only the user", rare(slot, spirit), rare(spirit), u, 0, 0.85 / (0.85 + u), fitGap("no grants additional skill slot")},
	} {
		pm, pt := profileOf(c.mine, "Rings"), profileOf(c.theirs, "Rings")
		cmp := Compare(c.mine, c.theirs)
		if !approx(cmp.Deficit, c.d) || !approx(cmp.Surplus, c.p) || !approx(cmp.Match, c.match) {
			t.Errorf("%s: D %v P %v match %v, want %v %v %v", c.name, cmp.Deficit, cmp.Surplus, cmp.Match, c.d, c.p, c.match)
		}
		if g := gapOf(pm, pt, cmp); g != c.gap || strings.Contains(g, "+0") {
			t.Errorf("%s: gap %q, want %q", c.name, g, c.gap)
		}
	}
	checkKey(t, profileOf(rare(slot), "Rings"), "stat_skill_slot", 1, u)
	// Two numbered lines of a stat only the listing has, summing to 0: the
	// gap names it without "+0".
	plus := vm("explicit", "explicit.stat_x", "+10 to Thing", 10, "P1", modvalue.Normal)
	minus := vm("implicit", "implicit.stat_x", "-10 to Thing", -10, "", modvalue.Normal)
	mine, theirs := rare(spirit), rare(spirit, plus, minus)
	if g := gapOf(profileOf(mine, "Rings"), profileOf(theirs, "Rings"), Compare(mine, theirs)); g != "has thing" {
		t.Errorf("summing to 0: gap %q", g)
	}
}

// A key the user's item has only derived (no units: mana from Intelligence) counts the listing's
// own units on it by how far it exceeds the user's amount: c = u′ × max(0, 1 − x/l) (spec 8.3).
func TestValueDerivedKey(t *testing.T) {
	intel := t1("stat_328541901", "+40 to Intelligence", 40)
	mana := t1("stat_1050105434", "+150 to maximum Mana", 150)
	mine := rare(intel)
	pm := profileOf(mine, "Rings")
	checkKey(t, pm, "mana", 80, 0)
	// A: the same plus a tier-1 mana mod: its mana is 150 + 2 × 40 = 230.
	a := rare(intel, mana)
	ca := Compare(mine, a)
	if want := 1 * (1 - 80.0/230); !approx(ca.Surplus, want) || ca.Deficit != 0 {
		t.Errorf("A: D %v P %v, want P %v", ca.Deficit, ca.Surplus, want)
	}
	if g := gapOf(pm, profileOf(a, "Rings"), ca); g != "+150 mana" {
		t.Errorf("A: gap %q", g)
	}
	// B: Intelligence only, like the user's: nothing.
	if cb := Compare(mine, rare(intel)); cb.Deficit != 0 || cb.Surplus != 0 {
		t.Errorf("B: %+v", cb)
	}
}

// The drivers: labels and amounts as the tooltip writes them, without "to" after "Total"; a
// two-number stat sums each number; a net reduction reads as one; a key's role comes only from
// mods giving it units.
func TestDrivers(t *testing.T) {
	chaos := t1("stat_2923486259", "+20% to Chaos Resistance", 20)
	str := vm("explicit", "explicit.stat_4080418644", "+30 to Strength", 30, "S1", modvalue.Key)
	life := t1("stat_3299347043", "+50 to maximum Life", 50)
	add1 := vm("explicit", "explicit.stat_1754445556", "Adds 1 to 30 Lightning Damage", 15.5, "P1", modvalue.Normal)
	add2 := vm("explicit", "explicit.stat_1754445556", "Adds 2 to 36 Lightning Damage", 19, "P2", modvalue.Normal)
	inc := vm("explicit", "explicit.stat_789117908", "30% increased Mana Regeneration Rate", 30, "S3", modvalue.Normal)
	red := vm("explicit", "explicit.stat_789117908", "40% reduced Mana Regeneration Rate", -40, "S4", modvalue.Normal)
	s := rare(chaos, str, life, add1, add2, inc, red)
	var got []string
	for _, d := range driversOf(s, "Rings") {
		got = append(got, fmt.Sprintf("%.2f %s|%s|%s", d.Units, d.Label, d.Amount, d.Role))
	}
	want := []string{
		"2.00 Total Strength|30|key",
		"1.85 Lightning Damage|3–66|normal",
		"1.25 Mana Regeneration Rate|−10%|normal",
		"1.00 Total Chaos Resistance|20%|normal",
		"1.00 Total maximum Life|110|normal",
	}
	if !slices.Equal(got, want) {
		t.Errorf("drivers =\n%q\nwant\n%q", got, want)
	}
}

// A label never contains "#": a stat text the label rules do not shorten
// loses its numbers (or "#") with the "%" or "+" attached, its spaces
// collapsed. Keep the short label where the wording allows it.
func TestLabelsWithoutHash(t *testing.T) {
	for text, want := range map[string]string{
		"Grants 1 additional Skill Slot":        "Grants additional Skill Slot",
		"Grants # additional Skill Slot":        "Grants additional Skill Slot",
		"Has 2 Charm Slots":                     "Has Charm Slots",
		"Has # Charm Slots":                     "Has Charm Slots",
		"Flasks gain 0.17 charges per Second":   "Flasks gain charges per Second",
		"Flasks gain # charges per Second":      "Flasks gain charges per Second",
		"#% increased Rarity of Items found":    "Rarity of Items found",
		"27% increased Rarity of Items found":   "Rarity of Items found",
		"+#% to Fire Resistance":                "Fire Resistance",
		"Bow Attacks fire +1 additional Arrows": "Bow Attacks fire additional Arrows",
	} {
		if got, _ := labelValue(text); got != want {
			t.Errorf("labelValue(%q) = %q, want %q", text, got, want)
		}
		if got := gapName("explicit.stat_1", text); strings.Contains(got, "#") || strings.Contains(got, "  ") {
			t.Errorf("gapName(%q) = %q", text, got)
		}
	}
	// The drivers of a ring with an extra skill slot and a belt's charm
	// slots: the label without the number, the number as the amount.
	slot := vm("implicit", "implicit.stat_skillslot", "Grants 1 additional Skill Slot", 1, "", modvalue.Key)
	charms := vm("implicit", "implicit.stat_charmslots", "Has 2 Charm Slots", 2, "", modvalue.Normal)
	for _, d := range driversOf(rare(slot, charms), "Rings") {
		if strings.Contains(d.Label, "#") || d.Label != "Grants additional Skill Slot" && d.Label != "Has Charm Slots" {
			t.Errorf("driver %+v", d)
		}
	}
}

// A value-0 line of a key that also has a numbered line is ignored: the key keeps the sum of its
// numbered lines and is no flag, in either order. A key is a flag only when none of its lines
// has a number.
func TestValueZeroLineBesideNumber(t *testing.T) {
	two := vm("implicit", "implicit.stat_charm", "Has 2 Charm Slots", 2, "", modvalue.Normal)
	one := vm("explicit", "explicit.stat_charm", "Has 1 Charm Slot", 0, "S1", modvalue.Normal)
	four := vm("implicit", "implicit.stat_charm", "Has 4 Charm Slots", 4, "", modvalue.Normal)
	for _, mine := range []*ItemSummary{rare(two, one), rare(one, two)} {
		p := profileOf(mine, "Belts")
		if kv := p["stat_charm"]; kv.Flag || kv.Amount != 2 || !approx(kv.Units, unknownTierFactor+1) {
			t.Errorf("key %+v, want amount 2, no flag", kv)
		}
		// The listing's 4 compares with 2: half the key's units again, not
		// all of them.
		if cmp := Compare(mine, rare(four)); !approx(cmp.Surplus, p["stat_charm"].Units) || cmp.Deficit != 0 {
			t.Errorf("against 4: D %v P %v", cmp.Deficit, cmp.Surplus)
		}
	}
}

// A user key with units whose lines net to 0 or less counts as absent: a listing that has the
// stat gets its units as surplus; one whose lines net to 0 as well is alike on it.
func TestValueNetZeroUserKey(t *testing.T) {
	plus := vm("explicit", "explicit.stat_x", "+10 to Thing", 10, "P1", modvalue.Normal)
	minus := vm("implicit", "implicit.stat_x", "-10 to Thing", -10, "", modvalue.Normal)
	big := t1("stat_x", "+50 to Thing", 50)
	mine := rare(plus, minus)
	if cmp := Compare(mine, rare(big)); cmp.Deficit != 0 || !approx(cmp.Surplus, 1) {
		t.Errorf("against +50: D %v P %v, want 0 and 1", cmp.Deficit, cmp.Surplus)
	}
	if cmp := Compare(mine, rare(plus, minus)); cmp.Deficit != 0 || cmp.Surplus != 0 {
		t.Errorf("against the same: D %v P %v", cmp.Deficit, cmp.Surplus)
	}
}
