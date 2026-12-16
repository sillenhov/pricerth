package price

import (
	"context"
	"math"
	"strconv"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/trade"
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
		mod("explicit", "explicit.stat_life", "+20 to maximum Life", 20), // second life line: merged with the first (70)
		mod("implicit", "implicit.stat_ms", "10% increased Movement Speed", 10),
		mod("explicit", "explicit.stat_fire", "+30% to Fire Resistance", 30),
		mod("explicit", "", "Adds 3 to 5 Damage", 4),
		mod("explicit", "explicit.stat_same", "+5 to Spirit", 5),
	}}
	theirs := &ItemSummary{Mods: []ItemMod{
		mod("fractured", "fractured.stat_life", "+60 to maximum Life", 60),
		mod("explicit", "explicit.stat_ms", "10% increased Movement Speed", 10), // pairs with the implicit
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
	want := []row{{DiffWorse, -10}, {DiffSame, 0}, {DiffWorse, -5}, {DiffBetter, 4}, {DiffSame, 0}, {DiffExtra, 0}}
	if len(c.Mods) != len(want) {
		t.Fatalf("mods = %+v", c.Mods)
	}
	for i, w := range want {
		if c.Mods[i].Kind != w.kind || c.Mods[i].Delta != w.delta {
			t.Errorf("mod %d = %+v, want %+v", i, c.Mods[i], w)
		}
	}
	if c.Mods[0].Mine.Text != "+70 to maximum Life" || c.Mods[0].Theirs.Text != "+60 to maximum Life" || c.Mods[1].Theirs.StatID != "explicit.stat_ms" ||
		c.Mods[5].Mine != nil || c.Mods[5].Theirs.StatID != "explicit.stat_new" {
		t.Errorf("pairing = %+v", c.Mods)
	}
	if c.Better != 1 || c.Worse != 2 || c.Missing != 0 || c.Extra != 1 {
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
	// An implicit line pairs as well (R3-3: one row per stat, whatever its source; across all
	// sources).
	c = Compare(mine, &ItemSummary{Mods: []ItemMod{mod("implicit", "implicit.stat_3299347043", "+81 to maximum Life", 81)}})
	if c.Missing != 0 || c.Extra != 0 || c.Better != 1 {
		t.Errorf("implicit = %+v", c)
	}
}

// Match is the share of the user's value units the listing reaches (spec 8.3);
// a mod without a tier counts unknownTierFactor of its role weight.
func TestCompareMatch(t *testing.T) {
	one := func(v float64) *ItemSummary {
		return &ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_1", "x", v)}}
	}
	for _, tc := range []struct {
		name         string
		mine, theirs *ItemSummary
		want         float64
	}{
		{"identical", one(5), one(5), 1},
		{"higher", one(10), one(20), 1},
		{"half", one(10), one(5), 0.5},
		{"absent", one(10), &ItemSummary{}, 0},
		{"no mods", &ItemSummary{}, &ItemSummary{}, 1},
		{"no units of yours", &ItemSummary{}, one(5), 1},
	} {
		if c := Compare(tc.mine, tc.theirs); !near(c.Match, tc.want) {
			t.Errorf("%s: Match = %v, want %v", tc.name, c.Match, tc.want)
		}
	}
	// The live ring: five paired mods of equal units and two extras (extras do
	// not count in Match).
	mine := &ItemSummary{}
	theirs := &ItemSummary{}
	for i, v := range [][2]float64{{27, 28}, {74, 97}, {13, 17}, {25, 40}, {18, 16}} {
		id := "explicit.stat_" + string(rune('a'+i))
		mine.Mods = append(mine.Mods, mod("explicit", id, "m", v[0]))
		theirs.Mods = append(theirs.Mods, mod("explicit", id, "m", v[1]))
	}
	theirs.Mods = append(theirs.Mods, mod("explicit", "explicit.stat_x", "x", 1), mod("explicit", "explicit.stat_y", "y", 2))
	want := (4 + 16.0/18) / 5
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
	if !near(c.Score, -2*modvalue.DefaultOpenSlotValue) || c.Direction() != -1 || c.Trash != 2 || c.Extra != 0 || c.Better != 0 || !near(c.Match, 1.0) || c.Incomparable {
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
	key, normal := modvalue.KeyWeight*unknownTierFactor, modvalue.NormalWeight*unknownTierFactor
	c := Compare(&ItemSummary{Mods: []ItemMod{projectile(1)}}, &ItemSummary{Mods: []ItemMod{projectile(2)}})
	// 1 → 2: 100 % more (clamped to 1) times the key's units.
	if c.Better != 1 || !near(c.Surplus, key) || !near(c.Score, key) || c.Direction() != 1 || c.Incomparable {
		t.Errorf("key better: %+v", c)
	}
	// Match is weighted by units: a key at 1/2 against a normal mod at 1.
	mine := &ItemSummary{Mods: []ItemMod{projectile(4), mod("explicit", "explicit.stat_1", "a", 5)}}
	theirs := &ItemSummary{Mods: []ItemMod{projectile(2), mod("explicit", "explicit.stat_1", "a", 5)}}
	if c := Compare(mine, theirs); !near(c.Match, (key*0.5+normal)/(key+normal)) || !near(c.Deficit, key*0.5) {
		t.Errorf("weighted match: %+v", c)
	}
	// Missing and extra mods weigh by role: D the missing normal, P the extras.
	c = Compare(&ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_1", "a", 5)}},
		&ItemSummary{Mods: []ItemMod{mod("explicit", "explicit.stat_2", "b", 5), projectile(1)}})
	if !near(c.Deficit, normal) || !near(c.Surplus, normal+key) || !near(c.Score, key) || c.Extra != 2 || c.Missing != 1 {
		t.Errorf("extras: %+v", c)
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

// Lines of one stat on one side are merged before pairing (spec section 6).
func TestCompareMergesSameStat(t *testing.T) {
	rar := "explicit.stat_3917489142"
	mine := &ItemSummary{Mods: []ItemMod{
		mod("explicit", rar, "14% increased Rarity of Items found", 14),
		mod("desecrated", "desecrated.stat_3917489142", "13% increased Rarity of Items found", 13),
	}}
	c := Compare(mine, &ItemSummary{Mods: []ItemMod{mod("explicit", rar, "31% increased Rarity of Items found", 31)}})
	if len(c.Mods) != 1 || c.Mods[0].Mine.Text != "27% increased Rarity of Items found" || c.Mods[0].Mine.Value != 27 ||
		c.Mods[0].Kind != DiffBetter || c.Mods[0].Delta != 4 || c.Missing != 0 || c.Better != 1 {
		t.Fatalf("one line theirs: %+v", c)
	}

	// Both sides on two lines.
	c = Compare(mine, &ItemSummary{Mods: []ItemMod{
		mod("explicit", rar, "19% increased Rarity of Items found", 19),
		mod("desecrated", "desecrated.stat_3917489142", "18% increased Rarity of Items found", 18),
	}})
	if len(c.Mods) != 1 || c.Mods[0].Mine.Value != 27 || c.Mods[0].Theirs.Value != 37 ||
		c.Mods[0].Theirs.Text != "37% increased Rarity of Items found" || c.Extra != 0 || c.Missing != 0 {
		t.Errorf("two lines each: %+v", c)
	}

	// A two-number line: the numbers are summed position by position.
	light := "explicit.stat_1754445556"
	c = Compare(&ItemSummary{Mods: []ItemMod{
		mod("explicit", light, "Adds 1 to 4 Lightning damage to Attacks", 2.5),
		mod("explicit", light, "Adds 3 to 66 Lightning damage to Attacks", 34.5),
	}}, &ItemSummary{})
	if len(c.Mods) != 1 || c.Mods[0].Mine.Text != "Adds 4 to 70 Lightning damage to Attacks" || c.Mods[0].Mine.Value != 37 {
		t.Errorf("adds: %+v", c.Mods)
	}

	// Texts that differ beyond their numbers: the first line's text, the summed value.
	c = Compare(&ItemSummary{Mods: []ItemMod{
		mod("explicit", "explicit.stat_s", "+10 to Spirit", 10),
		mod("crafted", "crafted.stat_s", "+5 to Spirit (crafted)", 5),
	}}, &ItemSummary{})
	if len(c.Mods) != 1 || c.Mods[0].Mine.Text != "+10 to Spirit" || c.Mods[0].Mine.Value != 15 {
		t.Errorf("different texts: %+v", c.Mods)
	}

	// Implicit and explicit lines of one stat merge too (R3-3; they did not).
	c = Compare(&ItemSummary{Mods: []ItemMod{
		mod("implicit", "implicit.stat_s", "+10 to Spirit", 10),
		mod("explicit", "explicit.stat_s", "+5 to Spirit", 5),
	}}, &ItemSummary{})
	if len(c.Mods) != 1 || c.Missing != 1 || c.Mods[0].Mine.Text != "+15 to Spirit" || c.Mods[0].Mine.Domain != "explicit" {
		t.Errorf("implicit + explicit: %+v", c.Mods)
	}

	// Roles: key wins, else the highest weight.
	for _, r := range []struct {
		a, b, want modvalue.Role
	}{
		{modvalue.Key, modvalue.Normal, modvalue.Key},
		{modvalue.Normal, modvalue.Key, modvalue.Key},
		{modvalue.Valuable, modvalue.Normal, modvalue.Valuable},
		{modvalue.Normal, modvalue.Valuable, modvalue.Valuable},
		{modvalue.Trash, modvalue.Trash, modvalue.Trash},
		{modvalue.Trash, modvalue.Normal, modvalue.Normal},
	} {
		c = Compare(&ItemSummary{Mods: []ItemMod{modR("explicit", "explicit.stat_r", "+1 to R", 1, r.a), modR("explicit", "explicit.stat_r", "+2 to R", 2, r.b)}}, &ItemSummary{})
		if len(c.Mods) != 1 || c.Mods[0].Mine.Role != r.want || c.Mods[0].Mine.Text != "+3 to R" {
			t.Errorf("%s + %s: %+v", r.a, r.b, c.Mods)
		}
	}

	// The tier is kept only when every line has it.
	tiered := func(tier string) ItemMod {
		m := mod("explicit", "explicit.stat_t", "+1 to T", 1)
		m.Tier = tier
		return m
	}
	if c := Compare(&ItemSummary{Mods: []ItemMod{tiered("S1"), tiered("S1")}}, &ItemSummary{}); c.Mods[0].Mine.Tier != "S1" {
		t.Errorf("same tiers: %+v", c.Mods[0].Mine)
	}
	if c := Compare(&ItemSummary{Mods: []ItemMod{tiered("S1"), tiered("S3")}}, &ItemSummary{}); c.Mods[0].Mine.Tier != "" {
		t.Errorf("different tiers: %+v", c.Mods[0].Mine)
	}

	// A key mod on two lines whose sum meets the bound is comparable.
	c = Compare(&ItemSummary{Mods: []ItemMod{projectile(2)}}, &ItemSummary{Mods: []ItemMod{projectile(1), projectile(1)}})
	if c.Incomparable || len(c.Mods) != 1 || c.Mods[0].Kind != DiffSame {
		t.Errorf("key on two lines: %+v", c)
	}
	// The summaries are not changed.
	if mine.Mods[0].Value != 14 || mine.Mods[1].Text != "13% increased Rarity of Items found" {
		t.Errorf("mine changed: %+v", mine.Mods)
	}
}

// A paired line scores its units times how much it differs, clamped to ±1
// (spec 8.3).
func TestCompareScoreByMagnitude(t *testing.T) {
	one := func(v float64, role modvalue.Role) *ItemSummary {
		return &ItemSummary{Mods: []ItemMod{modR("explicit", "explicit.stat_1", "x", v, role)}}
	}
	n := modvalue.Normal
	u := modvalue.NormalWeight * unknownTierFactor
	c := Compare(one(100, n), one(101, n))
	if !near(c.Score, u*0.01) || c.Better != 1 || c.Direction() != 0 {
		t.Errorf("100 → 101: %+v", c)
	}
	if c := Compare(one(100, n), one(50, n)); !near(c.Score, -u*0.5) || !near(c.Deficit, u*0.5) || c.Worse != 1 {
		t.Errorf("100 → 50: %+v", c)
	}
	if c := Compare(one(100, n), one(500, n)); !near(c.Score, u) {
		t.Errorf("100 → 500 (clamped): %+v", c)
	}
	// A line without a number (matcher value 0) is there or not: amount 1 on both sides (spec
	// 8.3).
	if c := Compare(one(0, n), one(0, n)); c.Deficit != 0 || c.Surplus != 0 || c.Match != 1 {
		t.Errorf("both without a number: %+v", c)
	}
	// A negative value of yours that is no reduction: your item does not have the stat, so the
	// listing's units are surplus.
	if c := Compare(one(-5, n), one(5, n)); !near(c.Score, u) || c.Deficit != 0 {
		t.Errorf("−5 → 5: %+v", c)
	}
	if c := Compare(one(5, n), one(5, n)); c.Score != 0 {
		t.Errorf("same: %+v", c)
	}
	if c := Compare(one(5, n), &ItemSummary{}); !near(c.Score, -u) || c.Missing != 1 {
		t.Errorf("missing: %+v", c)
	}
	if c := Compare(&ItemSummary{}, one(1, modvalue.Key)); !near(c.Score, modvalue.KeyWeight*unknownTierFactor) || c.Extra != 1 {
		t.Errorf("extra key: %+v", c)
	}
	if c := Compare(one(10, modvalue.Valuable), one(20, modvalue.Valuable)); !near(c.Score, modvalue.ValuableWeight*unknownTierFactor) {
		t.Errorf("valuable 10 → 20: %+v", c)
	}
	// The open-slot term: the user's slot value per slot.
	mine, theirs := one(100, n), one(101, n)
	mine.SlotsKnown, mine.OpenSuffixes, theirs.SlotsKnown = true, 1, true
	if c := Compare(mine, theirs); !near(c.Score, u*0.01-modvalue.DefaultOpenSlotValue) || !near(c.Deficit, modvalue.DefaultOpenSlotValue) {
		t.Errorf("with a slot: %+v", c)
	}
}

// Spec 7.3: a minor mod weighs modvalue.MinorWeight (0.5); a diff's role is
// key > trash > valuable > minor > normal over both sides.
func TestCompareMinorWeight(t *testing.T) {
	base := mod("explicit", "explicit.stat_1", "+50 to maximum Life", 50)
	acc := func(v float64) ItemMod {
		return modR("explicit", "explicit.stat_803737631", "+"+plain(v)+"0 to Accuracy Rating", v*10, modvalue.Minor)
	}
	u := modvalue.MinorWeight * unknownTierFactor
	c := Compare(&ItemSummary{Mods: []ItemMod{base}}, &ItemSummary{Mods: []ItemMod{base, acc(4)}})
	if !near(c.Score, u) || c.Extra != 1 {
		t.Errorf("minor extra: score %v, %+v", c.Score, c)
	}
	c = Compare(&ItemSummary{Mods: []ItemMod{base, acc(4)}}, &ItemSummary{Mods: []ItemMod{base}})
	if !near(c.Score, -u) || c.Missing != 1 {
		t.Errorf("minor missing: score %v", c.Score)
	}
	// A pair at twice the value: the minor mod's units.
	c = Compare(&ItemSummary{Mods: []ItemMod{acc(4)}}, &ItemSummary{Mods: []ItemMod{acc(8)}})
	if !near(c.Score, u) {
		t.Errorf("minor pair: score %v", c.Score)
	}
	for _, tc := range []struct {
		mine, theirs modvalue.Role
		want         modvalue.Role
	}{
		{modvalue.Minor, modvalue.Normal, modvalue.Minor},
		{modvalue.Normal, modvalue.Minor, modvalue.Minor},
		{modvalue.Minor, modvalue.Valuable, modvalue.Valuable},
		{modvalue.Trash, modvalue.Minor, modvalue.Trash},
		{modvalue.Minor, modvalue.Key, modvalue.Key},
	} {
		d := ModDiff{Mine: &ItemMod{Role: tc.mine}, Theirs: &ItemMod{Role: tc.theirs}}
		if got := roleOf(d); got != tc.want {
			t.Errorf("roleOf(%v, %v) = %v, want %v", tc.mine, tc.theirs, got, tc.want)
		}
	}
}

// One comparison row per stat, whatever its source. The live ring: "+13% to all Elemental
// Resistances" (explicit) against a Prismatic Ring's 9 % (its implicit) is one row, theirs
// lower.
func TestCompareOneRowPerStat(t *testing.T) {
	all := func(domain string, v float64) ItemMod {
		return mod(domain, domain+".stat_2901986750", "+"+strconv.FormatFloat(v, 'f', -1, 64)+"% to all Elemental Resistances", v)
	}
	c := Compare(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{all("explicit", 13)}}, &ItemSummary{Rarity: "Rare", Mods: []ItemMod{all("implicit", 9)}})
	if len(c.Mods) != 1 || c.Mods[0].Kind != DiffWorse || c.Mods[0].Mine.Value != 13 || c.Mods[0].Theirs.Value != 9 || c.Missing+c.Extra != 0 || c.Worse != 1 {
		t.Errorf("explicit against implicit: %+v", c.Mods)
	}
	// One side with the stat as implicit and as explicit: one row, summed.
	c = Compare(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{all("implicit", 9), mod("explicit", "explicit.stat_life", "+50 to maximum Life", 50), all("explicit", 13)}},
		&ItemSummary{Rarity: "Rare", Mods: []ItemMod{all("explicit", 20), mod("rune", "rune.stat_life", "+10 to maximum Life", 10)}})
	if len(c.Mods) != 2 || c.Mods[0].Mine.Value != 22 || c.Mods[0].Mine.Text != "+22% to all Elemental Resistances" || c.Mods[0].Kind != DiffWorse ||
		c.Mods[1].Mine.Value != 50 || c.Mods[1].Theirs.Value != 10 {
		t.Errorf("implicit and explicit summed: %+v", c.Mods)
	}
	// The row's role is the strongest of its lines; a key line behind an
	// implicit one still makes a listing without the stat incomparable.
	key := modR("explicit", "explicit.stat_proj", "+1 to Level of all Projectile Skills", 1, modvalue.Key)
	imp := modR("implicit", "implicit.stat_proj", "+1 to Level of all Projectile Skills", 1, modvalue.Normal)
	c = Compare(&ItemSummary{Rarity: "Rare", Mods: []ItemMod{imp, key}}, &ItemSummary{Rarity: "Rare"})
	if len(c.Mods) != 1 || c.Mods[0].Mine.Role != modvalue.Key || !c.Incomparable {
		t.Errorf("key behind an implicit: %+v, incomparable %v", c.Mods, c.Incomparable)
	}
	// Lines without a stat id pair by text across sources as well.
	c = Compare(&ItemSummary{Mods: []ItemMod{mod("explicit", "", "+74 to maximum Life", 74)}},
		&ItemSummary{Mods: []ItemMod{mod("implicit", "", "+81 to maximum Life", 81)}})
	if len(c.Mods) != 1 || c.Mods[0].Kind != DiffBetter {
		t.Errorf("text lines: %+v", c.Mods)
	}
}

// B3-I1: a key is judged on the lines the search filters (explicit group, enchant), summed per
// side, not on the merged row: the user's key stat partly on an implicit or rune line does not
// make a listing with the searched roll incomparable. The rows stay merged.
func TestCompareKeyOnSearchedLines(t *testing.T) {
	key, normal := modvalue.Key, modvalue.Normal
	// The case 1: skill levels, implicit +1 and explicit +1 against an explicit
	// +1.
	mine := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+1 to Level of all Spell Skills", Domain: "implicit", StatID: "implicit.stat_124131830", Value: 1, Role: key},
		{Text: "+80 to maximum Life", Domain: "explicit", StatID: "explicit.stat_3299347043", Value: 80, Tier: "P2", Role: normal},
		{Text: "+1 to Level of all Spell Skills", Domain: "explicit", StatID: "explicit.stat_124131830", Value: 1, Tier: "P1", Role: key},
	}}
	theirs := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+80 to maximum Life", Domain: "explicit", StatID: "explicit.stat_3299347043", Value: 80, Tier: "P2", Role: normal},
		{Text: "+1 to Level of all Spell Skills", Domain: "explicit", StatID: "explicit.stat_124131830", Value: 1, Tier: "P1", Role: key},
	}}
	c := compareIn("Amulets", mine, theirs)
	if c.Incomparable || c.Reason != "" || len(c.Mods) != 2 || c.Mods[0].Mine.Text != "+2 to Level of all Spell Skills" {
		t.Errorf("spell skills: incomparable %v (%q), rows %+v", c.Incomparable, c.Reason, c.Mods)
	}
	// The case 2: a user key on fire resistance, a Ruby Ring's implicit plus an explicit,
	// against a ring with the explicit only.
	mine2 := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+26% to Fire Resistance", Domain: "implicit", StatID: "implicit.stat_3372524247", Value: 26, Role: key},
		{Text: "+40% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 40, Tier: "S2", Role: key},
	}}
	theirs2 := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+25% to Cold Resistance", Domain: "implicit", StatID: "implicit.stat_4220027924", Value: 25, Role: normal},
		{Text: "+40% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 40, Tier: "S2", Role: key},
	}}
	if c := compareIn("Rings", mine2, theirs2); c.Incomparable {
		t.Errorf("fire resistance: incomparable (%q)", c.Reason)
	}
	// The explicit roll under the search's bound (0.9 × 40 = 36): incomparable,
	// the reason the searched line, not the merged "+66%".
	low := *theirs2
	low.Mods = []ItemMod{theirs2.Mods[0], {Text: "+35% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 35, Role: key}}
	if c := compareIn("Rings", mine2, &low); !c.Incomparable || c.Reason != "+40% to Fire Resistance" {
		t.Errorf("fire resistance under the bound: incomparable %v (%q)", c.Incomparable, c.Reason)
	}
	// A higher implicit does not make up for a missing explicit key.
	implicitOnly := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+2 to Level of all Spell Skills", Domain: "implicit", StatID: "implicit.stat_124131830", Value: 2, Role: key},
		{Text: "+80 to maximum Life", Domain: "explicit", StatID: "explicit.stat_3299347043", Value: 80, Role: normal},
	}}
	if c := compareIn("Amulets", mine, implicitOnly); !c.Incomparable || c.Reason != "+1 to Level of all Spell Skills" {
		t.Errorf("key only as an implicit: incomparable %v (%q)", c.Incomparable, c.Reason)
	}
	// A rune line of the stat on the listing does not count either.
	rune := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+40% to Fire Resistance", Domain: "rune", StatID: "rune.stat_3372524247", Value: 40, Role: key},
	}}
	if c := compareIn("Rings", mine2, rune); !c.Incomparable || c.Reason != "+40% to Fire Resistance" {
		t.Errorf("key only as a rune: incomparable %v (%q)", c.Incomparable, c.Reason)
	}
	// Missing the explicit key: incomparable.
	none := &ItemSummary{Rarity: "Rare", Mods: theirs.Mods[:1]}
	if c := compareIn("Amulets", mine, none); !c.Incomparable || c.Reason != "+1 to Level of all Spell Skills" {
		t.Errorf("no key: incomparable %v (%q)", c.Incomparable, c.Reason)
	}
	// Fractured, desecrated and crafted lines are searched with the explicit
	// ones: summed on each side.
	split := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+20% to Fire Resistance", Domain: "fractured", StatID: "fractured.stat_3372524247", Value: 20, Role: key},
		{Text: "+20% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 20, Role: key},
	}}
	if c := compareIn("Rings", mine2, split); c.Incomparable {
		t.Errorf("fractured + explicit 40: incomparable (%q)", c.Reason)
	}
	// An enchant is its own search group. Mine explicit 40 and enchant 10 against theirs
	// explicit 50: the enchant key is missing.
	enchanted := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+40% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 40, Role: key},
		{Text: "+10% to Fire Resistance", Domain: "enchant", StatID: "enchant.stat_3372524247", Value: 10, Role: key},
	}}
	fifty := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+50% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 50, Role: key},
	}}
	if c := compareIn("Rings", enchanted, fifty); !c.Incomparable || c.Reason != "+10% to Fire Resistance" {
		t.Errorf("explicit 40 + enchant 10 against explicit 50: incomparable %v (%q)", c.Incomparable, c.Reason)
	}
	// The text pass pairs lines without a stat id only within a search group: an id-less
	// explicit key is not made up by the same text as an implicit or an enchant.
	idless := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{
		{Text: "+1 to Level of all Minion Skills", Domain: "explicit", Value: 1, Role: key},
	}}
	for _, domain := range []string{"implicit", "enchant"} {
		other := &ItemSummary{Rarity: "Rare", Mods: []ItemMod{{Text: "+1 to Level of all Minion Skills", Domain: domain, Value: 1, Role: key}}}
		if c := compareIn("Amulets", idless, other); !c.Incomparable || c.Reason != "+1 to Level of all Minion Skills" {
			t.Errorf("id-less explicit key against an id-less %s line: incomparable %v (%q)", domain, c.Incomparable, c.Reason)
		}
	}
}

// B3-I1 through Run: the user's helmet has its key as an implicit and an explicit +1; five
// listings have the explicit +1 the search asks for. As (the probe on that build): 2.00 divine
// (2.00–5.99), over, low, "no listing close to yours", all 5 compared listings used.
func TestRunImplicitPlusExplicitKey(t *testing.T) {
	item := keyedMine()
	item.Mods = append([]parser.Mod{{Type: parser.ModImplicit, Text: "+1 to Level of all Projectile Skills", Values: []float64{1}}}, item.Mods...)
	api := newFakeAPI(t)
	api.prices = []trade.Price{div(1), div(2), div(3), div(4), div(5)}
	api.items = []map[string]any{keyedItem(true), keyedItem(true), keyedItem(true), keyedItem(true), keyedItem(true)}
	res := Run(context.Background(), item, opts(), api.deps(t, t.TempDir()), nil)
	st := map[ListingStatus]int{}
	for _, l := range res.Compared {
		st[l.Status]++
	}
	if res.Headline.Unit != UnitDivine || math.Abs(res.Headline.Value-2) > 0.005 || math.Abs(res.High.Value-5.99) > 0.005 ||
		res.Basis != BasisAbove || res.Confidence != ConfidenceLow || res.ConfidenceReason != "no listing close to yours" ||
		st[ListingUsed] != 5 || len(res.Compared) != 5 {
		t.Errorf("headline %v (%v–%v), basis %q, confidence %q (%q), statuses %v; want 2.00 divine (2.00–5.99), above, low, 5 used",
			res.Headline, res.Low, res.High, res.Basis, res.Confidence, res.ConfidenceReason, st)
	}
}
