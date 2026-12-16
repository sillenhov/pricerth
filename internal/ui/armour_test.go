package ui

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
)

// The Dread Pelt (items/body_dread_pelt.txt) as the user's item: its
// defences at 20 % quality, its local defence lines InProps (a line whose
// effect is already in a compared property, price.ItemMod.InProps).
func inProps(text string, v float64) *price.ItemMod {
	l := m(text, v)
	l.InProps = true
	return l
}

var (
	peltMine = &price.ItemSummary{Name: "Dread Pelt", BaseType: "Wolfskin Mantle", Rarity: "Rare", ItemLevel: 79,
		Props: []price.ItemProp{{Name: "Armour", Value: 620}, {Name: "Energy Shield", Value: 174}}}
	peltTheirs = &price.ItemSummary{Name: "Gale Shroud", BaseType: "Wolfskin Mantle", Rarity: "Rare", ItemLevel: 81,
		Props: []price.ItemProp{{Name: "Armour", Value: 700}, {Name: "Energy Shield", Value: 150}}}
	peltEntry = price.Listing{Amount: 3, Currency: "divine", Divine: 3, Status: price.ListingUsed,
		Indexed: testNow.Add(-2 * time.Hour), Item: peltTheirs}
)

// peltComparison is a hand-made listing against the Dread Pelt: the
// properties in the summary's order (Armour higher, Energy Shield lower),
// the modifier rows in the user's order, then the listing's extras.
func peltComparison() price.Comparison {
	return price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 79, Theirs: 81, Kind: price.DiffBetter},
			{Name: "Armour", Mine: 620, Theirs: 700, Kind: price.DiffBetter},
			{Name: "Energy Shield", Mine: 174, Theirs: 150, Kind: price.DiffWorse},
		},
		Mods: []price.ModDiff{
			// Both sides InProps: left out.
			{Mine: inProps("+31 to Armour", 31), Theirs: inProps("+51 to Armour", 51), Kind: price.DiffBetter},
			// The row's flag is the user's line's (price.ModDiff.InProps,
			// one definition for both sides): left out although the listed
			// line, merged with one that is not, is not InProps.
			{Mine: inProps("+9 to maximum Energy Shield", 9), Theirs: m("+30 to maximum Energy Shield", 30), Kind: price.DiffBetter},
			// The listed line InProps, the user's not: shown.
			{Mine: m("+15 to Strength", 15), Theirs: inProps("+25 to Strength", 25), Kind: price.DiffBetter},
			{Mine: inProps("70% increased Armour and Energy Shield", 70), Theirs: inProps("40% increased Armour and Energy Shield", 40), Kind: price.DiffWorse},
			{Mine: m("+209 to maximum Life", 209), Theirs: m("+180 to maximum Life", 180), Kind: price.DiffWorse},
			{Mine: m("+21% to Cold Resistance", 21), Theirs: m("+35% to Cold Resistance", 35), Kind: price.DiffBetter},
			// One side present: that side's flag.
			{Mine: inProps("20% increased Armour", 20), Kind: price.DiffMissing},
			{Mine: m("+5% to Chaos Resistance", 5), Kind: price.DiffMissing},
			{Theirs: inProps("+40 to Evasion Rating", 40), Kind: price.DiffExtra},
			{Theirs: m("+12% to Fire Resistance", 12), Kind: price.DiffExtra},
		},
		Match: 0.8, Better: 2, Worse: 2, Missing: 1, Extra: 1,
	}
}

// Armour and weapons. The property rows come first, in the summary's order, as one block; then
// the modifier rows as before (lower, higher, only theirs, equal, ignored), without the rows
// already in a compared property (price.ModDiff.InProps: the user's line's flag, or for a row
// only the listing has, the listed line's).
func TestTooltipArmour(t *testing.T) {
	v := buildTooltip(peltEntry, peltMine, peltComparison(), true, price.UnitDivine, testRates, testNow)
	want := []string{
		"Armour | 620 | 700 | higher",
		"Energy Shield | 174 | 150 | lower",
		"Maximum Life | 209 | 180 | lower",
		"Chaos Resistance | 5% | – | lower",
		"Strength | 15 | 25 | higher",
		"Cold Resistance | 21% | 35% | higher",
		"Fire Resistance | – | 12% | higher",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	// One "Armour" row: the property's.
	n := 0
	for _, r := range v.Rows {
		if r.Label == "Armour" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d Armour rows", n)
	}
}

// A listing without the user's item (no comparison): its properties, then
// its modifiers without the InProps lines.
func TestTooltipArmourWithoutMine(t *testing.T) {
	it := *peltTheirs
	it.Mods = []price.ItemMod{*inProps("+51 to Armour", 51), *m("+180 to maximum Life", 180),
		*inProps("40% increased Armour and Energy Shield", 40)}
	e := peltEntry
	e.Item = &it
	v := buildTooltip(e, nil, price.Comparison{}, false, price.UnitDivine, testRates, testNow)
	want := []string{"Armour |  | 700 | ", "Energy Shield |  | 150 | ", "Maximum Life |  | 180 | "}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows %q", got)
	}
}

// The Listings row's difference is the backend's Listing.Gap, which never
// names an InProps line; the overlay does not work one out of the
// comparison (where "+31 to Armour" → "+51 to Armour" is the largest
// difference of a modifier line).
func TestListingGapNotFromInProps(t *testing.T) {
	for _, gap := range []string{"−29 life", ""} {
		e := peltEntry
		c := peltComparison()
		e.Cmp, e.Gap, e.Standing = &c, gap, price.StandingSame
		vm := final(&price.Result{Headline: div(3), HeadlineSource: price.SourceTrade, Mine: peltMine,
			Sources: []price.SourceResult{{Source: price.SourceTrade, Estimate: div(3), Entries: []price.Listing{e}}}})
		lines := vm.listingLines(testNow)
		var row *listingRowView
		for i := range lines {
			if lines[i].Heading == "" {
				row = &lines[i].Row
			}
		}
		if row == nil {
			t.Fatalf("gap %q: no row in %q", gap, linesText(lines))
		}
		if row.Gap != gap || strings.Contains(strings.ToLower(row.Gap), "armour") {
			t.Errorf("gap %q: the row reads %q", gap, row.Gap)
		}
	}
}

// A stat whose line has no number says which side has it: "yes" for a side with the line, "–"
// for one without, coloured as a numbered row. A numbered stat is unchanged.
func TestTooltipNumberlessStat(t *testing.T) {
	curse := func() *price.ItemMod { return m("Immune to Curses", 0) }
	c := price.Comparison{Mods: []price.ModDiff{
		{Theirs: curse(), Kind: price.DiffExtra},
		{Mine: m("Cannot be Frozen", 0), Kind: price.DiffMissing},
		{Mine: m("Cannot be Ignited", 0), Theirs: m("Cannot be Ignited", 0), Kind: price.DiffSame},
		{Mine: m("+209 to maximum Life", 209), Theirs: m("+180 to maximum Life", 180), Kind: price.DiffWorse},
		// A line in the trade site's wording, its number a "#": no value either.
		{Theirs: m("Grants # additional Skill Slot", 0), Kind: price.DiffExtra},
	}, Match: 0.9}
	v := buildTooltip(peltEntry, peltMine, c, true, price.UnitDivine, testRates, testNow)
	want := []string{
		"Cannot be Frozen | yes | – | lower",
		"Maximum Life | 209 | 180 | lower",
		"Immune to Curses | – | yes | higher",
		"Grants additional Skill Slot | – | yes | higher",
		"Cannot be Ignited | yes | yes | equal",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	// Without a comparison the listing's line prints as before: no value.
	it := *peltTheirs
	it.Props = nil
	it.Mods = []price.ItemMod{*curse(), *m("+180 to maximum Life", 180)}
	e := peltEntry
	e.Item = &it
	v = buildTooltip(e, nil, price.Comparison{}, false, price.UnitDivine, testRates, testNow)
	if got, want := rowsText(v.Rows), []string{"Immune to Curses |  |  | ", "Maximum Life |  | 180 | "}; !reflect.DeepEqual(got, want) {
		t.Errorf("no comparison: %q, want %q", got, want)
	}
}

// A weapon priced by its DPS. Its damage properties come first as a block, its local damage and
// attack speed lines are hidden (InProps), its critical hit line is shown.
func TestTooltipWeapon(t *testing.T) {
	mine := &price.ItemSummary{Name: "Plague Thunder", BaseType: "Fanatic Bow", Rarity: "Rare", ItemLevel: 79}
	theirs := &price.ItemSummary{Name: "Doom Song", BaseType: "Fanatic Bow", Rarity: "Rare", ItemLevel: 80}
	e := price.Listing{Amount: 4, Currency: "divine", Divine: 4, Status: price.ListingUsed,
		Indexed: testNow.Add(-time.Hour), Item: theirs}
	c := price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 79, Theirs: 80, Kind: price.DiffBetter},
			{Name: "Physical Damage", Mine: 269, Theirs: 240, Kind: price.DiffWorse},
			{Name: "Attacks per Second", Mine: 1.36, Theirs: 1.4, Kind: price.DiffBetter},
			{Name: price.PropTotalDPS, Mine: 428.4, Theirs: 380, Kind: price.DiffWorse},
		},
		Mods: []price.ModDiff{
			{Mine: inProps("125% increased Physical Damage", 125), Theirs: inProps("110% increased Physical Damage", 110), Kind: price.DiffWorse},
			{Mine: m("+148 to Accuracy Rating", 148), Theirs: m("+130 to Accuracy Rating", 130), Kind: price.DiffWorse},
			{Mine: inProps("Adds 23 to 34 Physical Damage", 28.5), Kind: price.DiffMissing},
			{Mine: inProps("13% increased Attack Speed", 13), Theirs: inProps("16% increased Attack Speed", 16), Kind: price.DiffBetter},
			{Mine: m("+1.5% to Critical Hit Chance", 1.5), Theirs: m("+2.1% to Critical Hit Chance", 2.1), Kind: price.DiffBetter},
			{Theirs: inProps("Adds 5 to 9 Physical Damage", 7), Kind: price.DiffExtra},
		},
		Match: 0.85, Worse: 3, Better: 2,
	}
	v := buildTooltip(e, mine, c, true, price.UnitDivine, testRates, testNow)
	want := []string{
		"Physical Damage | 269 | 240 | lower",
		"Attacks per Second | 1.36 | 1.4 | higher",
		"Total DPS | 428.4 | 380 | lower",
		"Accuracy Rating | 148 | 130 | lower",
		"Critical Hit Chance | 1.5% | 2.1% | higher",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
}
