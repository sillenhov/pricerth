package craft

import (
	"slices"
	"testing"

	"pricerth/internal/htc"
)

// TestRollLines covers spec §4.5's cases 1–4 with values from upstream's data: one "#" per range, a
// number baked into the template (it is a slot too), a fixed range printed as its number alone, a
// decimal range, a negative range on a "reduced" text, a hybrid, and a template the ranges do not fit.
func TestRollLines(t *testing.T) {
	for _, tc := range []struct {
		text   string
		ranges [][2]float64
		lines  []string
		plain  string
		ok     bool
	}{
		{"+#% to Fire Resistance", [][2]float64{{26, 30}}, []string{"+28(26-30)% to Fire Resistance"}, "+28% to Fire Resistance", true},
		{"Adds 1 to # Lightning damage to Attacks", [][2]float64{{1, 4}, {60, 71}}, []string{"Adds 2(1-4) to 65(60-71) Lightning damage to Attacks"}, "Adds 2 to 65 Lightning damage to Attacks", true},
		{"Adds 1 to # Lightning damage to Attacks", [][2]float64{{1, 1}, {4, 6}}, []string{"Adds 1 to 5(4-6) Lightning damage to Attacks"}, "Adds 1 to 5 Lightning damage to Attacks", true},
		{"# Life Regeneration per second", [][2]float64{{13.1, 18}}, []string{"15.5(13.1-18) Life Regeneration per second"}, "15.5 Life Regeneration per second", true},
		{"#% reduced Charm Charges used", [][2]float64{{-10, -8}}, []string{"9(8-10)% reduced Charm Charges used"}, "9% reduced Charm Charges used", true},
		{"5% increased Light Radius\n#% increased Mana Regeneration Rate", [][2]float64{{15, 15}, {18, 22}},
			[]string{"15% increased Light Radius", "20(18-22)% increased Mana Regeneration Rate"}, "15% increased Light Radius\n20% increased Mana Regeneration Rate", true},
		{"Adds # to # Fire damage", [][2]float64{{1, 2}}, nil, "", false},
		// Case 3: no "#", the numbers do not match the ranges, every range fixed: the text as it is.
		{"Adds 1 to 2 Cold damage", [][2]float64{{1, 1}, {2, 2}, {3, 3}}, []string{"Adds 1 to 2 Cold damage"}, "Adds 1 to 2 Cold damage", true},
		// A written sign takes the value's sign.
		{"+#% to Chaos Resistance", [][2]float64{{-17, -13}}, []string{"-15(13-17)% to Chaos Resistance"}, "-15% to Chaos Resistance", true},
		// No number at all.
		{"Bow Attacks fire an additional Arrow", nil, []string{"Bow Attacks fire an additional Arrow"}, "Bow Attacks fire an additional Arrow", true},
	} {
		r := &htc.Roll{Text: tc.text, Ranges: tc.ranges}
		lines, ok := rollLines(r)
		if ok != tc.ok || !slices.Equal(lines, tc.lines) {
			t.Errorf("rollLines(%q, %v) = %q, %v; want %q, %v", tc.text, tc.ranges, lines, ok, tc.lines, tc.ok)
		}
		plain, ok := rollText(r)
		if ok != tc.ok || plain != tc.plain {
			t.Errorf("rollText(%q, %v) = %q, %v; want %q, %v", tc.text, tc.ranges, plain, ok, tc.plain, tc.ok)
		}
	}
}

func TestRangeText(t *testing.T) {
	for _, tc := range []struct {
		text   string
		ranges [][2]float64
		want   string
		ok     bool
	}{
		{"+#% to Fire Resistance", [][2]float64{{16, 30}}, "+(16–30)% to Fire Resistance", true},
		{"5% increased Light Radius\n#% increased Mana Regeneration Rate", [][2]float64{{15, 15}, {13, 22}},
			"15% increased Light Radius\n(13–22)% increased Mana Regeneration Rate", true},
		{"#% reduced Charm Charges used", [][2]float64{{-25, -8}}, "(8–25)% reduced Charm Charges used", true},
		{"Adds 1 to # Lightning damage to Attacks", [][2]float64{{1, 4}, {60, 71}}, "Adds (1–4) to (60–71) Lightning damage to Attacks", true},
		{"Adds # to # Fire damage", [][2]float64{{1, 2}}, "", false},
	} {
		got, ok := rangeText(tc.text, tc.ranges)
		if got != tc.want || ok != tc.ok {
			t.Errorf("rangeText(%q, %v) = %q, %v; want %q, %v", tc.text, tc.ranges, got, ok, tc.want, tc.ok)
		}
	}
}
