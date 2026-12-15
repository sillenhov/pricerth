package price

import (
	"math"
	"testing"

	"pricerth/internal/modvalue"
)

func mod(domain, id, text string, v float64) ItemMod {
	return ItemMod{Text: text, Domain: domain, StatID: id, Value: v}
}

func TestCompareProps(t *testing.T) {
	mine := &ItemSummary{ItemLevel: 80, Quality: 10, Props: []ItemProp{{"Armour", 400}, {"Spirit", 30}, {"Block chance", 20}}}
	theirs := &ItemSummary{ItemLevel: 80, Props: []ItemProp{{"Armour", 450}, {"Block chance", 15}, {"Energy Shield", 50}}}
	c := Compare(mine, theirs)
	want := []PropDiff{
		{"Item Level", 80, 80, DiffSame},
		{"Quality", 10, 0, DiffMissing},
		{"Armour", 400, 450, DiffBetter},
		{"Spirit", 30, 0, DiffMissing},
		{"Block chance", 20, 15, DiffWorse},
		{"Energy Shield", 0, 50, DiffExtra},
	}
	if len(c.Props) != len(want) {
		t.Fatalf("props = %+v", c.Props)
	}
	for i, w := range want {
		if c.Props[i] != w {
			t.Errorf("prop %d = %+v, want %+v", i, c.Props[i], w)
		}
	}
	// Neither has quality: no line.
	c = Compare(&ItemSummary{ItemLevel: 1}, &ItemSummary{ItemLevel: 2})
	if len(c.Props) != 1 || c.Props[0].Name != "Item Level" || c.Props[0].Kind != DiffBetter {
		t.Errorf("props = %+v", c.Props)
	}
}

func TestCompareModsPairing(t *testing.T) {
	mine := &ItemSummary{Mods: []ItemMod{
		mod("explicit", "explicit.stat_life", "+50 to maximum Life", 50),
		mod("explicit", "explicit.stat_life", "+20 to maximum Life", 20), // second life: no partner
		mod("implicit", "implicit.stat_ms", "10% increased Movement Speed", 10),
		mod("explicit", "explicit.stat_fire", "+30% to Fire Resistance", 30),
		mod("explicit", "", "Adds 3 to 5 Damage", 4),
		mod("explicit", "explicit.stat_same", "+5 to Spirit", 5),
	}}
	theirs := &ItemSummary{Mods: []ItemMod{
		mod("fractured", "fractured.stat_life", "+60 to maximum Life", 60),
		mod("explicit", "explicit.stat_ms", "10% increased Movement Speed", 10), // implicit does not pair with explicit
		mod("crafted", "crafted.stat_fire", "+25% to Fire Resistance", 25),
		mod("explicit", "", "Adds 7 to 9 Damage", 8),
		mod("explicit", "explicit.stat_same", "+5 to Spirit", 5),
		mod("explicit", "explicit.stat_new", "+1 to Level", 1),
	}}
	c := Compare(mine, theirs)
	type row struct {
		kind  DiffKind
		delta float64
	}
	want := []row{{DiffBetter, 10}, {DiffMissing, 0}, {DiffMissing, 0}, {DiffWorse, -5}, {DiffBetter, 4}, {DiffSame, 0}, {DiffExtra, 0}, {DiffExtra, 0}}
	if len(c.Mods) != len(want) {
		t.Fatalf("mods = %+v", c.Mods)
	}
	for i, w := range want {
		if c.Mods[i].Kind != w.kind || c.Mods[i].Delta != w.delta {
			t.Errorf("mod %d = %+v, want %+v", i, c.Mods[i], w)
		}
	}
	if c.Mods[0].Theirs.Text != "+60 to maximum Life" || c.Mods[1].Theirs != nil || c.Mods[6].Mine != nil || c.Mods[6].Theirs.Text != "+10% increased Movement Speed" && c.Mods[6].Theirs.StatID != "explicit.stat_ms" {
		t.Errorf("pairing = %+v", c.Mods)
	}
	if c.Better != 2 || c.Worse != 1 || c.Missing != 2 || c.Extra != 2 {
		t.Errorf("counts = %d better %d worse %d missing %d extra", c.Better, c.Worse, c.Missing, c.Extra)
	}
}

func TestCompareModsWithoutIDs(t *testing.T) {
	mine := &ItemSummary{Mods: []ItemMod{mod("explicit", "", "+14 to Maximum LIFE", 14), mod("explicit", "", "+3 to Level of all Skills", 3)}}
	theirs := &ItemSummary{Mods: []ItemMod{mod("explicit", "", "+20 to maximum life", 20)}}
	c := Compare(mine, theirs)
	if len(c.Mods) != 2 || c.Mods[0].Kind != DiffBetter || c.Mods[0].Delta != 6 || c.Mods[1].Kind != DiffMissing {
		t.Errorf("mods = %+v", c.Mods)
	}
}

func TestCompareNil(t *testing.T) {
	x := &ItemSummary{ItemLevel: 5, Mods: []ItemMod{mod("explicit", "a", "a", 1)}}
	for _, c := range []Comparison{Compare(nil, x), Compare(x, nil), Compare(nil, nil)} {
		if len(c.Props) != 0 || len(c.Mods) != 0 || c.Better+c.Worse+c.Missing+c.Extra != 0 {
			t.Errorf("comparison = %+v", c)
		}
	}
}

func TestCompareTextFallbackWhenOneSideHasID(t *testing.T) {
	mine := &ItemSummary{Mods: []ItemMod{mod("explicit", "", "+74 to maximum Life", 74)}}
	theirs := &ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_3299347043", "+81 to maximum Life", 81)}}
	c := Compare(mine, theirs)
	if len(c.Mods) != 1 || c.Mods[0].Kind != DiffBetter || c.Mods[0].Delta != 7 || c.Mods[0].Mine == nil || c.Mods[0].Theirs == nil ||
		c.Better != 1 || c.Missing != 0 || c.Extra != 0 {
		t.Errorf("comparison = %+v", c)
	}
	// Other direction, and a crafted mod pairs with an explicit one.
	c = Compare(&ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_1", "+10 to Spirit", 10)}},
		&ItemSummary{Mods: []ItemMod{mod("crafted", "", "+8 to Spirit", 8)}})
	if len(c.Mods) != 1 || c.Mods[0].Kind != DiffWorse || c.Missing+c.Extra != 0 {
		t.Errorf("reverse = %+v", c)
	}
	// Different texts stay missing + extra; so do different domain groups.
	c = Compare(mine, &ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_9", "+81 to maximum Mana", 81)}})
	if len(c.Mods) != 2 || c.Missing != 1 || c.Extra != 1 || c.Better != 0 {
		t.Errorf("different text = %+v", c)
	}
	c = Compare(mine, &ItemSummary{Mods: []ItemMod{mod("implicit", "implicit.stat_3299347043", "+81 to maximum Life", 81)}})
	if c.Missing != 1 || c.Extra != 1 {
		t.Errorf("different group = %+v", c)
	}
}

func TestCompareMatch(t *testing.T) {
	one := func(v float64) *ItemSummary {
		return &ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_1", "x", v)}}
	}
	if c := Compare(one(5), one(5)); c.Match != 1 {
		t.Errorf("identical = %v", c.Match)
	}
	if c := Compare(one(-10), one(10)); c.Match != 0 {
		t.Errorf("opposite signs = %v", c.Match)
	}
	if c := Compare(one(0), one(0)); c.Match != 1 {
		t.Errorf("both zero = %v", c.Match)
	}
	if c := Compare(&ItemSummary{}, &ItemSummary{}); c.Match != 1 {
		t.Errorf("no mods = %v", c.Match)
	}
	if c := Compare(one(-10), one(-5)); !near(c.Match, 0.5) {
		t.Errorf("negatives = %v", c.Match)
	}
	// The live ring: five paired mods and two extras.
	mine := &ItemSummary{}
	theirs := &ItemSummary{}
	for i, v := range [][2]float64{{27, 28}, {74, 97}, {13, 17}, {25, 40}, {18, 16}} {
		id := "explicit.stat_" + string(rune('a'+i))
		mine.Mods = append(mine.Mods, mod("explicit", id, "m", v[0]))
		theirs.Mods = append(theirs.Mods, mod("explicit", id, "m", v[1]))
	}
	theirs.Mods = append(theirs.Mods, mod("explicit", "explicit.stat_x", "x", 1), mod("explicit", "explicit.stat_y", "y", 2))
	want := (27.0/28 + 74.0/97 + 13.0/17 + 25.0/40 + 16.0/18) / 7
	if c := Compare(mine, theirs); math.Abs(c.Match-want) > 1e-9 {
		t.Errorf("ring match = %v, want %v", c.Match, want)
	}
}

func TestCompareDirection(t *testing.T) {
	for _, c := range []struct {
		name         string
		score        float64
		incomparable bool
		want         int
	}{
		{"better", 1.5, false, 1},
		{"just above the dead band", 0.26, false, 1},
		{"at the dead band", 0.25, false, 0},
		{"about even", 0, false, 0},
		{"worse", -1, false, -1},
		{"incomparable beats a good score", 3, true, -1},
	} {
		got := Comparison{Score: c.score, Incomparable: c.incomparable}.Direction()
		if got != c.want {
			t.Errorf("%s: Direction = %d, want %d", c.name, got, c.want)
		}
	}
}

func modR(domain, id, text string, v float64, role modvalue.Role) ItemMod {
	m := mod(domain, id, text, v)
	m.Role = role
	return m
}

func fourMods() []ItemMod {
	return []ItemMod{
		mod("explicit", "explicit.stat_1", "+50 to maximum Life", 50),
		mod("explicit", "explicit.stat_2", "+30% to Fire Resistance", 30),
		mod("explicit", "explicit.stat_3", "+20 to Spirit", 20),
		mod("explicit", "explicit.stat_4", "+10 to Strength", 10),
	}
}

func TestCompareTrashVsOpenSlot(t *testing.T) {
	mine := &ItemSummary{Mods: fourMods(), OpenPrefixes: 1, OpenSuffixes: 1, SlotsKnown: true}
	theirs := &ItemSummary{SlotsKnown: true, Mods: append(fourMods(),
		modR("explicit", "explicit.stat_lr", "20% increased Light Radius", 20, modvalue.Trash),
		modR("explicit", "explicit.stat_lk", "Gain 5 Life per enemy killed", 5, modvalue.Trash))}
	c := Compare(mine, theirs)
	if !near(c.Score, -1.0) || c.Direction() != -1 || c.Trash != 2 || c.Extra != 0 || c.Better != 0 || !near(c.Match, 1.0) || c.Incomparable {
		t.Errorf("comparison = %+v", c)
	}
	// Without known slots there is no slot term.
	mine.SlotsKnown = false
	if c := Compare(mine, theirs); c.Score != 0 || c.Direction() != 0 {
		t.Errorf("unknown slots: score %v", c.Score)
	}
	// A configured open slot value is used.
	mine.SlotsKnown, mine.OpenSlotValue = true, 0.2
	if c := Compare(mine, theirs); !near(c.Score, -0.4) {
		t.Errorf("custom slot value: score %v", c.Score)
	}
}

func TestCompareTrashIgnoredOnBothSides(t *testing.T) {
	mine := &ItemSummary{Mods: []ItemMod{modR("explicit", "explicit.stat_lr", "10% increased Light Radius", 10, modvalue.Trash), mod("explicit", "explicit.stat_1", "a", 5)}}
	theirs := &ItemSummary{Mods: []ItemMod{modR("explicit", "explicit.stat_lr", "40% increased Light Radius", 40, modvalue.Trash), mod("explicit", "explicit.stat_1", "a", 5)}}
	c := Compare(mine, theirs)
	if c.Better != 0 || c.Trash != 1 || c.Match != 1 || c.Score != 0 {
		t.Errorf("comparison = %+v", c)
	}
	// Your own trash that theirs lacks is not "missing".
	c = Compare(mine, &ItemSummary{Mods: theirs.Mods[1:]})
	if c.Missing != 0 || c.Match != 1 || c.Score != 0 {
		t.Errorf("trash missing counted: %+v", c)
	}
}

func projectile(v float64) ItemMod {
	return modR("explicit", "explicit.stat_1202301673", "+"+plain(v)+" to Level of all Projectile Skills", v, modvalue.Key)
}

func plain(v float64) string { return string(rune('0' + int(v))) }

func TestCompareKeyMissingIncomparable(t *testing.T) {
	mine := &ItemSummary{Mods: append(fourMods(), projectile(1))}
	theirs := &ItemSummary{Mods: fourMods()}
	c := Compare(mine, theirs)
	if !c.Incomparable || c.Reason != "+1 to Level of all Projectile Skills" || c.Direction() != -1 || c.Missing != 1 {
		t.Errorf("comparison = %+v", c)
	}
	// Their extra key mod does not make them incomparable.
	if c := Compare(theirs, mine); c.Incomparable {
		t.Errorf("reverse = %+v", c)
	}
}

func TestCompareKeyUnderRolled(t *testing.T) {
	mine := &ItemSummary{Mods: []ItemMod{projectile(2)}}
	if c := Compare(mine, &ItemSummary{Mods: []ItemMod{projectile(1)}}); !c.Incomparable || c.Direction() != -1 {
		t.Errorf("+1 vs +2: %+v", c)
	}
	if c := Compare(mine, &ItemSummary{Mods: []ItemMod{projectile(2)}}); c.Incomparable {
		t.Errorf("equal: %+v", c)
	}
	// 0.9 x 1 rounds to 1: the same roll is fine.
	if c := Compare(&ItemSummary{Mods: []ItemMod{projectile(1)}}, &ItemSummary{Mods: []ItemMod{projectile(1)}}); c.Incomparable {
		t.Errorf("+1 vs +1: %+v", c)
	}
}

func TestCompareKeyWeights(t *testing.T) {
	c := Compare(&ItemSummary{Mods: []ItemMod{projectile(1)}}, &ItemSummary{Mods: []ItemMod{projectile(2)}})
	if c.Better != 1 || !near(c.Score, modvalue.KeyWeight) || c.Direction() != 1 || c.Incomparable {
		t.Errorf("key better: %+v", c)
	}
	// Match is weighted: a key pair at 1/2 closeness against a normal pair at 1.
	mine := &ItemSummary{Mods: []ItemMod{projectile(2), mod("explicit", "explicit.stat_1", "a", 5)}}
	theirs := &ItemSummary{Mods: []ItemMod{projectile(4), mod("explicit", "explicit.stat_1", "a", 5)}}
	if c := Compare(mine, theirs); !near(c.Match, (2*0.5+1)/3) {
		t.Errorf("weighted match = %v", c.Match)
	}
	// Extras and missing mods weigh by role and sign.
	c = Compare(&ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_1", "a", 5)}},
		&ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_2", "b", 5), projectile(1)}})
	if !near(c.Score, -1+1+2) || c.Extra != 2 || c.Missing != 1 {
		t.Errorf("extras: %+v", c)
	}
}

func TestClosenessEdgeCases(t *testing.T) {
	cases := []struct {
		a, b, want float64
	}{
		{math.Inf(1), math.Inf(1), 0},
		{math.NaN(), 5, 0},
		{5, math.Inf(-1), 0},
		{1e-200, 2e-200, 0.5},
		{-1e-200, -4e-200, 0.25},
		{0, 3, 0},
		{-2, 2, 0},
		{0, 0, 1},
	}
	for _, c := range cases {
		if got := closeness(c.a, c.b); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("closeness(%g, %g) = %g, want %g", c.a, c.b, got, c.want)
		}
	}
}

func TestCompareKeyOnlyInSearchedDomains(t *testing.T) {
	key := func(domain string) *ItemSummary {
		return &ItemSummary{Mods: []ItemMod{modR(domain, domain+".stat_1", "+1 to Level of all Projectile Skills", 1, modvalue.Key)}}
	}
	for domain, want := range map[string]bool{"explicit": true, "fractured": true, "desecrated": true, "crafted": true, "enchant": true,
		"implicit": false, "rune": false, "skill": false} {
		if c := Compare(key(domain), &ItemSummary{}); c.Incomparable != want {
			t.Errorf("%s key mod missing: Incomparable = %v, want %v", domain, c.Incomparable, want)
		}
	}
}
