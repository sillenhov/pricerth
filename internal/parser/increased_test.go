package parser

import (
	"strings"
	"testing"
)

// TestParseIncreasedGloomLash: a real 1.0 game copy. Three resistance headers end in "— 22% Increased"
// (the crafted "Verisium" raises the magnitudes of explicit resistance modifiers) and print each roll
// and its tier's range before the increase. Values, Ranges and Text are the effective numbers, each
// v + v × 22 / 100 truncated toward zero; PrintedValues and PrintedRanges are the printed ones; Raw is
// the line as copied. The crafted line, under a header without the marker, is untouched.
func TestParseIncreasedGloomLash(t *testing.T) {
	it := parseFixture(t, "thirdparty/sidekick_Gloom_Lash_30154a14.txt")
	for _, tc := range []struct {
		i             int
		text, raw     string
		values        []float64
		ranges        []Range
		printed       []float64
		printedRanges []Range
		tags          []string
	}{
		{5, "+40% to Lightning Resistance", "+33(31-35)% to Lightning Resistance", []float64{40}, []Range{{37, 42}}, []float64{33}, []Range{{31, 35}}, []string{"Elemental", "Lightning", "Resistance"}},
		{6, "+35% to Fire Resistance", "+29(26-30)% to Fire Resistance", []float64{35}, []Range{{31, 36}}, []float64{29}, []Range{{26, 30}}, []string{"Elemental", "Fire", "Resistance"}},
		{7, "+15% to Chaos Resistance", "+13(12-15)% to Chaos Resistance", []float64{15}, []Range{{14, 18}}, []float64{13}, []Range{{12, 15}}, []string{"Chaos", "Resistance"}},
	} {
		m := it.Mods[tc.i]
		expect(t, "Increased", m.Increased, 22)
		expect(t, "Text", m.Text, tc.text)
		expect(t, "Raw", m.Raw, tc.raw)
		expect(t, "Values", m.Values, tc.values)
		expect(t, "Ranges", m.Ranges, tc.ranges)
		expect(t, "PrintedValues", m.PrintedValues, tc.printed)
		expect(t, "PrintedRanges", m.PrintedRanges, tc.printedRanges)
		expect(t, "Tags", m.Tags, tc.tags)
	}
	crafted := it.Mods[4]
	expect(t, "crafted Text", crafted.Text, "22% increased Explicit Resistance Modifier magnitudes")
	expect(t, "crafted Values", crafted.Values, []float64{22})
	expect(t, "crafted Ranges", crafted.Ranges, []Range{{20, 30}})
	expect(t, "crafted Unscalable", crafted.Unscalable, true)
	for i, m := range it.Mods {
		if i >= 5 {
			continue
		}
		if m.Increased != 0 || m.PrintedValues != nil || m.PrintedRanges != nil {
			t.Errorf("mod %d (%s): Increased %d, PrintedValues %v, PrintedRanges %v; want 0, nil, nil", i, m.Text, m.Increased, m.PrintedValues, m.PrintedRanges)
		}
	}
}

// TestParseIncreased: the marker's other forms and the arithmetic, on made-up headers and lines
// (the repository has one game copy with the marker, the belt above). The rule is the reference
// overlay's (Exiled Exchange 2, advanced-mod-desc.ts applyIncr): v + v × N / 100, plus
// Number.EPSILON, truncated toward zero, to an integer, or to two decimals for a roll written
// with decimals (its value or a bound of its range). Only a number printed with a range,
// v(lo-hi), is a roll and is increased; a number printed without one (a constant of the wording,
// "40% of Glory", "per 100 maximum Life", "6m"; or a stat whose tier has one value, "to 3")
// stays as printed, so the line still matches its trade stat.
func TestParseIncreased(t *testing.T) {
	const head = "Item Class: Rings\nRarity: Rare\nTest Loop\nSapphire Ring\n--------\nItem Level: 80\n--------\n"
	type want struct {
		text          string
		increased     int
		values        []float64
		ranges        []Range
		printed       []float64
		printedRanges []Range
		tags          []string
	}
	for _, tc := range []struct {
		name, body string
		want       []want
	}{
		{"marker and no tags", "{ Prefix Modifier \"Vigorous\" (Tier: 4) — 20% Increased }\n+10(8-12) to maximum Life\n",
			[]want{{"+12 to maximum Life", 20, []float64{12}, []Range{{9, 14}}, []float64{10}, []Range{{8, 12}}, nil}}},
		{"decimal stat", "{ Suffix Modifier \"of the Leech\" (Tier: 1) — Life, Physical, Attack — 20% Increased }\n1.5(1.2-1.8)% of Physical Attack Damage Leeched as Life\n",
			[]want{{"1.8% of Physical Attack Damage Leeched as Life", 20, []float64{1.8}, []Range{{1.44, 2.16}}, []float64{1.5}, []Range{{1.2, 1.8}}, []string{"Life", "Physical", "Attack"}}}},
		// 1.9 + 1.9 × 20 / 100 = 2.28, and 2.28 × 100 is 227.99999999999997 in floating point: truncated
		// without the epsilon it would be 2.27.
		{"the overlay's epsilon", "{ Suffix Modifier \"of the Leech\" (Tier: 1) — Life, Physical, Attack — 20% Increased }\n1.9(1.5-1.9)% of Physical Attack Damage Leeched as Life\n",
			[]want{{"2.28% of Physical Attack Damage Leeched as Life", 20, []float64{2.28}, []Range{{1.8, 2.28}}, []float64{1.9}, []Range{{1.5, 1.9}}, []string{"Life", "Physical", "Attack"}}}},
		{"an integer value of a decimal roll", "{ Suffix Modifier \"of Immortality\" (Tier: 1) — Life — 20% Increased }\nRegenerate 30(29.1-33) Life per second\n",
			[]want{{"Regenerate 36 Life per second", 20, []float64{36}, []Range{{34.92, 39.6}}, []float64{30}, []Range{{29.1, 33}}, []string{"Life"}}}},
		{"negative value", "{ Suffix Modifier \"of Test\" — Elemental, Fire, Resistance — 22% Increased }\n-10(-12--8)% to Fire Resistance\n",
			[]want{{"-12% to Fire Resistance", 22, []float64{-12}, []Range{{-14, -9}}, []float64{-10}, []Range{{-12, -8}}, []string{"Elemental", "Fire", "Resistance"}}}},
		{"two numbers, one without a range", "{ Prefix Modifier \"Electrocuting\" (Tier: 1) — Damage, Elemental, Lightning, Attack — 20% Increased }\nAdds 1 to 60(48-59) Lightning damage to Attacks\n",
			[]want{{"Adds 1 to 72 Lightning damage to Attacks", 20, []float64{1, 72}, []Range{{}, {57, 70}}, []float64{1, 60}, []Range{{}, {48, 59}}, []string{"Damage", "Elemental", "Lightning", "Attack"}}}},
		{"hybrid: every line scaled", "{ Prefix Modifier \"Test\" (Tier: 2) — Defences — 20% Increased }\n+20(15-25) to Armour\n10(8-12)% increased Armour\n",
			[]want{
				{"+24 to Armour", 20, []float64{24}, []Range{{18, 30}}, []float64{20}, []Range{{15, 25}}, []string{"Defences"}},
				{"12% increased Armour", 20, []float64{12}, []Range{{9, 14}}, []float64{10}, []Range{{8, 12}}, []string{"Defences"}},
			}},
		// No real fixture can carry this case (Gloom Lash's Unscalable line sits under an unmarked header):
		// this row alone pins that an Unscalable line is not increased.
		{"an Unscalable line under a marked header", "{ Prefix Modifier \"Test\" — Defences — 20% Increased }\n+20(15-25) to Armour\n22(20-30)% increased Explicit Resistance Modifier magnitudes — Unscalable Value\n",
			[]want{
				{"+24 to Armour", 20, []float64{24}, []Range{{18, 30}}, []float64{20}, []Range{{15, 25}}, []string{"Defences"}},
				{"22% increased Explicit Resistance Modifier magnitudes", 20, []float64{22}, []Range{{20, 30}}, []float64{22}, []Range{{20, 30}}, []string{"Defences"}},
			}},
		{"a constant of the wording: 40% of Glory", "{ Desecrated Prefix Modifier \"Ulaman's\" (Tier: 1) — Attack — 20% Increased }\n25(20-30)% chance for Skills to retain 40% of Glory on use\n",
			[]want{{"30% chance for Skills to retain 40% of Glory on use", 20, []float64{30, 40}, []Range{{24, 36}}, []float64{25, 40}, []Range{{20, 30}}, []string{"Attack"}}}},
		{"no number with a range: per 100 maximum Life", "{ Desecrated Prefix Modifier \"Amanamu's\" (Tier: 1) — Damage, Fire — 20% Increased }\n2 to 4 Fire Thorns damage per 100 maximum Life\n",
			[]want{{"2 to 4 Fire Thorns damage per 100 maximum Life", 20, []float64{2, 4, 100}, nil, []float64{2, 4, 100}, nil, []string{"Damage", "Fire"}}}},
		{"a constant of the wording: 6m", "{ Suffix Modifier \"of Test\" (Tier: 1) — Damage, Attack — 20% Increased }\nProjectiles deal 20(15-25)% increased Damage with Hits against Enemies further than 6m\n",
			[]want{{"Projectiles deal 24% increased Damage with Hits against Enemies further than 6m", 20, []float64{24, 6}, []Range{{18, 30}}, []float64{20, 6}, []Range{{15, 25}}, []string{"Damage", "Attack"}}}},
		{"a one-value stat: to 3", "{ Prefix Modifier \"Heated\" (Tier: 4) — Damage, Elemental, Fire, Attack — 20% Increased }\nAdds 2(1-2) to 3 Fire damage to Attacks\n",
			[]want{{"Adds 2 to 3 Fire damage to Attacks", 20, []float64{2, 3}, []Range{{1, 2}}, []float64{2, 3}, []Range{{1, 2}}, []string{"Damage", "Elemental", "Fire", "Attack"}}}},
		// The rule's cost: at 40 % the game's "to 3" is worth 4, and it reads 3.
		{"a one-value stat at 40 %: to 3 stays 3", "{ Prefix Modifier \"Heated\" (Tier: 4) — Damage, Elemental, Fire, Attack — 40% Increased }\nAdds 2(1-2) to 3 Fire damage to Attacks\n",
			[]want{{"Adds 2 to 3 Fire damage to Attacks", 40, []float64{2, 3}, []Range{{1, 2}}, []float64{2, 3}, []Range{{1, 2}}, []string{"Damage", "Elemental", "Fire", "Attack"}}}},
		{"N = 0", "{ Prefix Modifier \"Vigorous\" (Tier: 4) — Life — 0% Increased }\n+10(8-12) to maximum Life\n",
			[]want{{"+10 to maximum Life", 0, []float64{10}, []Range{{8, 12}}, nil, nil, []string{"Life"}}}},
		{"no marker", "{ Prefix Modifier \"Vigorous\" (Tier: 4) — Life }\n+10(8-12) to maximum Life\n",
			[]want{{"+10 to maximum Life", 0, []float64{10}, []Range{{8, 12}}, nil, nil, []string{"Life"}}}},
	} {
		it, err := Parse(head + tc.body)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(it.Mods) != len(tc.want) {
			t.Fatalf("%s: %d mods; want %d", tc.name, len(it.Mods), len(tc.want))
		}
		for i, w := range tc.want {
			m := it.Mods[i]
			name := tc.name + ": "
			expect(t, name+"Text", m.Text, w.text)
			expect(t, name+"Raw", m.Raw, strings.Split(strings.TrimSuffix(tc.body, "\n"), "\n")[1+i])
			expect(t, name+"Increased", m.Increased, w.increased)
			expect(t, name+"Values", m.Values, w.values)
			expect(t, name+"Ranges", m.Ranges, w.ranges)
			expect(t, name+"PrintedValues", m.PrintedValues, w.printed)
			expect(t, name+"PrintedRanges", m.PrintedRanges, w.printedRanges)
			expect(t, name+"Tags", m.Tags, w.tags)
		}
	}
}
