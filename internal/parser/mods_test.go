package parser

import (
	"testing"
)

func TestParseHeader(t *testing.T) {
	tests := []struct {
		line string
		want header
	}{
		{`{ Prefix Modifier "Hoarder's" (Tier: 1) }`, header{typ: tExp, affix: aPre, name: "Hoarder's", tier: 1}},
		{`{ Suffix Modifier "of the Volcano" (Tier: 3) — Elemental, Fire, Resistance }`,
			header{typ: tExp, affix: aSuf, name: "of the Volcano", tier: 3, tags: []string{"Elemental", "Fire", "Resistance"}}},
		{`{ Implicit Modifier }`, header{typ: tImp, affix: aImpl}},
		{`{ Implicit Modifier — Charm }`, header{typ: tImp, affix: aImpl, tags: []string{"Charm"}}},
		{`{ Unique Modifier — Life, Mana }`, header{typ: tExp, affix: aUniq, tags: []string{"Life", "Mana"}}},
		{`{ Fractured Prefix Modifier "Overseer's" (Tier: 2) — Minion, Gem }`, header{typ: tFrac, affix: aPre, name: "Overseer's", tier: 2, tags: []string{"Minion", "Gem"}}},
		{`{ Desecrated Suffix Modifier "of Amanamu" (Tier: 1) }`, header{typ: tDes, affix: aSuf, name: "of Amanamu", tier: 1}},
		{`{ Crafted Suffix Modifier "of the Essence" — Speed }`, header{typ: tCra, affix: aSuf, name: "of the Essence", tags: []string{"Speed"}}},
		{`{ Crafted Prefix Modifier "Verisium" }`, header{typ: tCra, affix: aPre, name: "Verisium"}},
		{`{ Corruption Enhancement — Mana }`, header{typ: tEnch, tags: []string{"Mana"}}},
		{`{ Enhancement }`, header{typ: tEnch}},
		{`{ Vaal Unique Modifier }`, header{typ: tExp, affix: aUniq}},
		{`{ Prefix Modifier "Breeding" }`, header{typ: tExp, affix: aPre, name: "Breeding"}},
		{`{ Suffix Modifier "of Pain" (Tier: 2) (Rank: 3) }`, header{typ: tExp, affix: aSuf, name: "of Pain", tier: 2}},
		{`{ Suffix Modifier "of the Maelstrom" (Tier: 3) — Elemental, Lightning, Resistance — 22% Increased }`,
			header{typ: tExp, affix: aSuf, name: "of the Maelstrom", tier: 3, tags: []string{"Elemental", "Lightning", "Resistance"}, incr: 22}},
		{`{ Prefix Modifier "Vigorous" (Tier: 4) — 20% Increased }`, header{typ: tExp, affix: aPre, name: "Vigorous", tier: 4, incr: 20}},
		{`{ Prefix Modifier "X" — 0% Increased }`, header{typ: tExp, affix: aPre, name: "X"}},
		{`{ Prefix Modifier "Vigorous" (Tier: 4) — Life — 0% Increased }`, header{typ: tExp, affix: aPre, name: "Vigorous", tier: 4, tags: []string{"Life"}}},
		{`{ Prefix Modifier "Vigorous" (Tier: 4) — Life — Increased }`, header{typ: tExp, affix: aPre, name: "Vigorous", tier: 4, tags: []string{"Life"}}},
		{`{{ Implicit Modifier }}`, header{typ: tImp, affix: aImpl}},
	}
	for _, tt := range tests {
		got, ok := parseHeader(tt.line)
		if !ok {
			t.Errorf("parseHeader(%q) not recognized", tt.line)
			continue
		}
		expect(t, tt.line, got, tt.want)
	}
	for _, line := range []string{"+82 to Armour", "Item Level: 3", "{ unterminated"} {
		if _, ok := parseHeader(line); ok {
			t.Errorf("parseHeader(%q) recognized a non-header", line)
		}
	}
}

func TestCleanModLine(t *testing.T) {
	tests := []struct {
		raw        string
		text       string
		typ        ModType // "" = no aSuf
		unscalable bool
		values     []float64
		ranges     []Range
	}{
		{"+82(72-85) to Armour", "+82 to Armour", "", false, []float64{82}, []Range{{72, 85}}},
		{"19(16-19)% increased Rarity of Items found", "19% increased Rarity of Items found", "", false, []float64{19}, []Range{{16, 19}}},
		{"4(3-4) to 8(5-8) added Attack Cold Damage", "4 to 8 added Attack Cold Damage", "", false, []float64{4, 8}, []Range{{3, 4}, {5, 8}}},
		{"Players gain 33(35-30)% reduced Flask Charges", "Players gain 33% reduced Flask Charges", "", false, []float64{33}, []Range{{30, 35}}},
		{"+4(3) to Level of all Attack Skills", "+4 to Level of all Attack Skills", "", false, []float64{4}, []Range{{3, 3}}},
		{"17.1(13.1-18) Life Regeneration per second", "17.1 Life Regeneration per second", "", false, []float64{17.1}, []Range{{13.1, 18}}},
		{"-4(-5--3) Physical Damage taken", "-4 Physical Damage taken", "", false, []float64{-4}, []Range{{-5, -3}}},
		{"+10% to Fire Resistance (rune)", "+10% to Fire Resistance", ModRune, false, []float64{10}, nil},
		{"+10% to Fire Resistance (added rune)", "+10% to Fire Resistance", ModRune, false, []float64{10}, nil},
		{"Allocates Cooked (enchant)", "Allocates Cooked", ModEnchant, false, nil, nil},
		{"+26% to Cold Resistance (implicit)", "+26% to Cold Resistance", ModImplicit, false, []float64{26}, nil},
		{"25(23-25)% increased Attack Speed (fractured)", "25% increased Attack Speed", ModFractured, false, []float64{25}, []Range{{23, 25}}},
		{"+32 to Armour (desecrated)", "+32 to Armour", ModDesecrated, false, []float64{32}, nil},
		{"+3 to Level of all Spell Skills (crafted)", "+3 to Level of all Spell Skills", ModCrafted, false, []float64{3}, nil},
		{"Pain Attunement — Unscalable Value", "Pain Attunement", "", true, nil, nil},
		{"22(20-30)% increased Explicit Resistance Modifier magnitudes — Unscalable Value", "22% increased Explicit Resistance Modifier magnitudes", "", true, []float64{22}, []Range{{20, 30}}},
		{"+1,500 to maximum Life", "+1500 to maximum Life", "", false, []float64{1500}, nil},
		{"Adds 1 to 20(15-25) Lightning Damage", "Adds 1 to 20 Lightning Damage", "", false, []float64{1, 20}, []Range{{}, {15, 25}}},
		{"Allocates Incendiary()", "Allocates Incendiary", "", false, nil, nil},
	}
	for _, tt := range tests {
		got := cleanModLine(tt.raw)
		expect(t, tt.raw+" text", got.text, tt.text)
		expect(t, tt.raw+" type", got.typ, tt.typ)
		expect(t, tt.raw+" unscalable", got.unscalable, tt.unscalable)
		expect(t, tt.raw+" values", got.values, tt.values)
		expect(t, tt.raw+" ranges", got.ranges, tt.ranges)
	}
}

func TestParseNote(t *testing.T) {
	tests := []struct {
		line string
		want *PriceNote
	}{
		{"Note: ~b/o 5 chaos", note("~b/o", 5, "chaos")},
		{"Note: ~price 1 mirror", note("~price", 1, "mirror")},
		{"Note: ~b/o 1.5 divine", note("~b/o", 1.5, "divine")},
		{"Note: ~b/o 1/2 divine", note("~b/o", 0.5, "divine")},
		{"Note: ~price 3 greater-exalted-orb", note("~price", 3, "greater-exalted-orb")},
		{"Note: anything goes", nil},
		{"Note: ~b/o lots chaos", nil},
	}
	for _, tt := range tests {
		expect(t, tt.line, parseNote(tt.line), tt.want)
	}
}

func TestParseRequires(t *testing.T) {
	tests := []struct {
		line string
		want Requirements
	}{
		{"Requires: Level 36, 24 Str, 24 Int", Requirements{Level: 36, Str: 24, Int: 24}},
		{"Requires: Level 90 (unmet), 125 (augmented) Int", Requirements{Level: 90, Int: 125}},
		{"Requires: 78 (unmet) Intelligence", Requirements{Int: 78}},
		{"Requires: Level 61, 31 (augmented) Str, 31 (augmented) Dex", Requirements{Level: 61, Str: 31, Dex: 31}},
		{"Requires: Any Martial Weapon", Requirements{}},
	}
	for _, tt := range tests {
		var got Requirements
		parseRequires(tt.line, &got)
		expect(t, tt.line, got, tt.want)
	}
}

func TestPropertyValue(t *testing.T) {
	tests := []struct {
		value string
		want  float64
		ok    bool
	}{
		{"130 (augmented)", 130, true},
		{"+20% (augmented)", 20, true},
		{"5.00%", 5, true},
		{"39-72", 55.5, true},
		{"414-1,043 (augmented)", 728.5, true},
		{"27-36 (fire), 9-13 (cold), 5-82 (lightning)", 31.5 + 11 + 43.5, true},
		{"0.60 (augmented)", 0.6, true},
		{"Medium", 0, false},
		{"30 Spirit", 0, false},
		{"Allies in your Presence deal (75-89)% increased Damage", 0, false},
		{"50% reduced effect of Curses on you", 0, false},
	}
	for _, tt := range tests {
		got, ok := propertyValue(tt.value)
		if ok != tt.ok || (ok && !approxEqual(got, tt.want)) {
			t.Errorf("propertyValue(%q) = %v, %v; want %v, %v", tt.value, got, ok, tt.want, tt.ok)
		}
	}
}

func approxEqual(a, b float64) bool {
	d := a - b
	return d < 1e-9 && d > -1e-9
}
