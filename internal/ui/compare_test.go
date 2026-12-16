package ui

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/price"
)

// Spec §7.2: labels and values from the mod text, first matching rule wins.
func TestModLabelValue(t *testing.T) {
	tests := []struct {
		text, label, value string
	}{
		// The spec's examples.
		{"+158 to maximum Mana", "Maximum Mana", "158"},
		{"14% increased Rarity of Items found", "Rarity of Items found", "14%"},
		{"+83% total Elemental Resistance", "Total Elemental Resistance", "83%"},
		{"Adds 3 to 66 Lightning damage to Attacks", "Lightning damage to Attacks", "3–66"},
		{"Grants 1 additional Skill Slot", "Grants additional Skill Slot", "1"},
		{"Immobilise enemies at 12% buildup instead of 100%", "Immobilise enemies at #% buildup instead of #%", "12% / 100%"},
		// More of each rule.
		{"+30% to Fire Resistance", "Fire Resistance", "30%"},
		{"-10% to Chaos Resistance", "Chaos Resistance", "−10%"},
		{"+1 to Level of all Spell Skills", "Level of all Spell Skills", "1"},
		{"10% reduced Attribute Requirements", "Attribute Requirements", "−10%"},
		{"16% increased Cast Speed", "Cast Speed", "16%"},
		{"Adds 1.5 to 3 Fire Damage", "Fire Damage", "1.5–3"},
		{"Gain 10% of Damage as Extra Fire Damage", "Gain #% of Damage as Extra Fire Damage", "10%"},
		{"Leeches 5.5% of Physical Damage as Life", "Leeches #% of Physical Damage as Life", "5.5%"},
		{"Cannot be Frozen", "Cannot be Frozen", ""},
		{"+2 to 4 Physical Thorns damage", "# to # Physical Thorns damage", "+2–4"},
	}
	for _, tt := range tests {
		label, value := modLabelValue(tt.text)
		if label != tt.label || value != tt.value {
			t.Errorf("modLabelValue(%q) = %q, %q; want %q, %q", tt.text, label, value, tt.label, tt.value)
		}
	}
}

// B: the fallback writes the text as a template (every number, with a "+" or "−" directly before
// it, as "#"; a "%" after it stays). One "#" that can go without leaving a gap is dropped with
// its "%"; otherwise the template is the label, the trade site's wording. A text that already
// has "#" is read the same way. The value column keeps the numbers.
func TestLabelFallback(t *testing.T) {
	tests := []struct {
		text, label, value string
	}{
		// One number that can go: dropped, rolled or as "#".
		{"Grants 1 additional Skill Slot", "Grants additional Skill Slot", "1"},
		{"Grants # additional Skill Slot", "Grants additional Skill Slot", ""},
		{"Has 2 Charm Slots", "Has Charm Slots", "2"},
		{"Has # Charm Slots", "Has Charm Slots", ""},
		{"Flasks gain 0.17 charges per Second", "Flasks gain charges per Second", "0.17"},
		{"Flasks gain # charges per Second", "Flasks gain charges per Second", ""},
		// First word: dropped, the label capitalised.
		{"12% chance to revive one of your Persistent Minions when you kill an",
			"Chance to revive one of your Persistent Minions when you kill an", "12%"},
		// Two numbers or more: the template.
		{"Increases Movement Speed by 25%, plus 1% per 12 Evasion Rating, up to a maximum of 75%",
			"Increases Movement Speed by #%, plus #% per # Evasion Rating, up to a maximum of #%", "25% / 1% / 12 / 75%"},
		{"Increases Movement Speed by #%, plus #% per # Evasion Rating, up to a maximum of #%",
			"Increases Movement Speed by #%, plus #% per # Evasion Rating, up to a maximum of #%", ""},
		{"Immobilise enemies at 12% buildup instead of 100%", "Immobilise enemies at #% buildup instead of #%", "12% / 100%"},
		{"12% chance to gain Onslaught for 3 seconds when you kill an",
			"#% chance to gain Onslaught for # seconds when you kill an", "12% / 3"},
		{"+2 to 4 Physical Thorns damage", "# to # Physical Thorns damage", "+2–4"},
		{"# to # Physical Thorns damage", "# to # Physical Thorns damage", ""},
		// The last word: the template.
		{"Enemies in your Presence are Slowed by 12%", "Enemies in your Presence are Slowed by #%", "12%"},
		{"Enemies in your Presence are Slowed by #%", "Enemies in your Presence are Slowed by #%", ""},
		{"Your Hits can Penetrate Elemental Resistances down to a minimum of -50%",
			"Your Hits can Penetrate Elemental Resistances down to a minimum of #%", "−50%"},
		// After one of the words that needs its number: the template.
		{"Gain Onslaught for every 10 Rage", "Gain Onslaught for every # Rage", "10"},
		// Inside a word, or a letter right after it: kept.
		{"Gains x3 Rage on Hit", "Gains x# Rage on Hit", "3"},
		{"Deals 2x Damage to Rare Monsters", "Deals #x Damage to Rare Monsters", "2"},
		// "equal" needs the number after it.
		{"Grants Armour equal 10 times your Strength", "Grants Armour equal # times your Strength", "10"},
		{"Trigger a Skill with 20 Power", "Trigger a Skill with # Power", "20"},
		{"Deals damage equal to 12 Life", "Deals damage equal to # Life", "12"},
		// Not followed by a space and a letter: the template.
		{"Has 2, sometimes 3 Sockets", "Has #, sometimes # Sockets", "2 / 3"},
		{"Gains 5%, then more", "Gains #%, then more", "5%"},
		{"Has 3: Charm Slots", "Has #: Charm Slots", "3"},
		// Before one of those words: the template (decision, report).
		{"Gain 10% of Damage as Extra Fire Damage", "Gain #% of Damage as Extra Fire Damage", "10%"},
		{"12% of Damage taken Recouped as Life", "#% of Damage taken Recouped as Life", "12%"},
		{"#% of Damage taken Recouped as Life", "#% of Damage taken Recouped as Life", ""},
		// Clean before, unchanged (the named rules).
		{"+30% to Fire Resistance", "Fire Resistance", "30%"},
		{"+158 to maximum Mana", "Maximum Mana", "158"},
		{"14% increased Rarity of Items found", "Rarity of Items found", "14%"},
		{"Adds 3 to 66 Lightning damage to Attacks", "Lightning damage to Attacks", "3–66"},
		{"Cannot be Frozen", "Cannot be Frozen", ""},
		{"+#% to Fire Resistance", "Fire Resistance", ""},
		{"#% increased Cast Speed", "Cast Speed", ""},
	}
	for _, tt := range tests {
		label, value := modLabelValue(tt.text)
		if label != tt.label || value != tt.value {
			t.Errorf("modLabelValue(%q) = %q, %q; want %q, %q", tt.text, label, value, tt.label, tt.value)
		}
	}
}

var (
	tipMine = &price.ItemSummary{Name: "Skull Whorl", BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 75,
		OpenPrefixes: 1, OpenSuffixes: 1, SlotsKnown: true}
	tipItem = &price.ItemSummary{Name: "Bramble Quill", BaseType: "Topaz Ring", Rarity: "Rare", ItemLevel: 82,
		OpenPrefixes: 0, OpenSuffixes: 2, SlotsKnown: true}
	tipEntry = price.Listing{Amount: 19.3, Currency: "exalted", Divine: 19.3 / 195.8, Status: price.ListingUsed,
		Indexed: testNow.Add(-14 * time.Hour), Item: tipItem}
)

func m(text string, v float64) *price.ItemMod {
	return &price.ItemMod{Text: text, Domain: "explicit", Value: v}
}

// The spec's example tooltip, in the spec's row order: lower, higher, only
// theirs, equal, ignored.
func tipComparison() price.Comparison {
	key := m("+1 to Level of all Spell Skills", 1)
	key.Role = modvalue.Key
	light := m("15% increased Light Radius", 15)
	light.Role = modvalue.Trash
	return price.Comparison{
		Props: []price.PropDiff{
			{Name: "Item Level", Mine: 75, Theirs: 82, Kind: price.DiffBetter},
			{Name: "Energy Shield", Mine: 130, Theirs: 120, Kind: price.DiffWorse},
		},
		Mods: []price.ModDiff{
			{Mine: m("+158 to maximum Mana", 158), Theirs: m("+177 to maximum Mana", 177), Kind: price.DiffBetter},
			{Mine: m("+83% total Elemental Resistance", 83), Theirs: m("+72% total Elemental Resistance", 72), Kind: price.DiffWorse},
			{Mine: key, Theirs: key, Kind: price.DiffSame},
			{Mine: m("14% increased Rarity of Items found", 27), Theirs: m("28% increased Rarity of Items found", 28), Kind: price.DiffBetter},
			{Mine: light, Kind: price.DiffMissing},
			{Mine: m("+20 to Strength", 20), Kind: price.DiffMissing},
			{Mine: m("Adds 3 to 66 Lightning damage to Attacks", 34.5), Theirs: m("Adds 3 to 66 Lightning damage to Attacks", 34.5), Kind: price.DiffSame},
			{Theirs: m("16% increased Cast Speed", 16), Kind: price.DiffExtra},
		},
		Match: 0.61, Better: 2, Worse: 1, Missing: 1, Extra: 1,
		Note: price.QualityNote,
	}
}

func rowsText(rows []tipRow) []string {
	var out []string
	for _, r := range rows {
		s := fmt.Sprintf("%s | %s | %s | %s", r.Label, r.Yours, r.Theirs, r.Class)
		if r.Key {
			s += " key"
		}
		if r.Ignored {
			s += " ignored"
		}
		out = append(out, s)
	}
	return out
}

func TestTooltip(t *testing.T) {
	v := buildTooltip(tipEntry, tipMine, tipComparison(), true, price.UnitExalted, testRates, testNow)
	if !v.OK || v.Title != "Bramble Quill" || v.RarityClass != "rare" || v.Price != "19.3 ex" {
		t.Fatalf("header %+v", v)
	}
	if v.Info != "Topaz Ring, level 82, listed 14 h ago" || v.Match != "61% match" {
		t.Errorf("info %q match %q", v.Info, v.Match)
	}
	want := []string{
		"Energy Shield | 130 | 120 | lower",
		"Total Elemental Resistance | 83% | 72% | lower",
		"Strength | 20 | – | lower",
		"Maximum Mana | 158 | 177 | higher",
		"Rarity of Items found | 14% | 28% | higher",
		"Cast Speed | – | 16% | higher",
		"Level of all Spell Skills | 1 | 1 | equal key",
		"Lightning damage to Attacks | 3–66 | 3–66 | equal",
		"Light Radius | 15% | – |  ignored",
	}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows:\n got %q\nwant %q", got, want)
	}
	// Open prefix and suffix counts each have their own row.
	if got := rowsText(v.Slots); !reflect.DeepEqual(got, []string{"Open prefixes | 1 | 0 | ", "Open suffixes | 1 | 2 | "}) {
		t.Errorf("slots %q", got)
	}
	if v.Note != "defences and physical DPS compared at 20% quality" {
		t.Errorf("note %q", v.Note)
	}
}

func TestTooltipIncomparable(t *testing.T) {
	c := price.Comparison{Incomparable: true, Reason: "+1 to Level of all Spell Skills", Match: 0.3, Mods: tipComparison().Mods}
	v := buildTooltip(tipEntry, tipMine, c, true, price.UnitExalted, testRates, testNow)
	if v.Reason != "Cannot be compared: it lacks +1 to Level of all Spell Skills." || v.Rows != nil || v.Slots != nil || v.Match != "" {
		t.Errorf("%+v", v)
	}
	e := tipEntry
	e.Status = price.ListingIncomparable
	v = buildTooltip(e, tipMine, price.Comparison{Match: 0.3}, true, price.UnitExalted, testRates, testNow)
	if v.Reason != "Cannot be compared: it lacks a key mod of yours." {
		t.Errorf("by status: %q", v.Reason)
	}
}

func TestTooltipWithoutMine(t *testing.T) {
	it := *tipItem
	it.Props = []price.ItemProp{{Name: "Energy Shield", Value: 120}}
	it.Mods = []price.ItemMod{*m("+177 to maximum Mana", 177)}
	e := tipEntry
	e.Item = &it
	v := buildTooltip(e, nil, price.Comparison{}, false, price.UnitExalted, testRates, testNow)
	if v.Match != "" || v.Slots != nil {
		t.Errorf("%+v", v)
	}
	want := []string{"Energy Shield |  | 120 | ", "Maximum Mana |  | 177 | "}
	if got := rowsText(v.Rows); !reflect.DeepEqual(got, want) {
		t.Errorf("rows %q", got)
	}
}

func TestTooltipNoItem(t *testing.T) {
	e := tipEntry
	e.Item = nil
	if v := tooltipFor(nil, e, tipMine, price.UnitExalted, testRates, testNow); v.OK {
		t.Error("entry without an item must have no tooltip")
	}
}

// A listing in a currency without a rate shows its price as listed.
func TestTooltipUnpricedListing(t *testing.T) {
	e := tipEntry
	e.Status, e.Amount, e.Currency, e.CurrencyName, e.Divine = price.ListingUnpriced, 2, "mirror", "Mirror of Kalandra", 0
	if v := tooltipFor(nil, e, tipMine, price.UnitExalted, testRates, testNow); v.Price != "2 Mirror of Kalandra" {
		t.Errorf("price %q", v.Price)
	}
	e.CurrencyName = ""
	if v := tooltipFor(nil, e, tipMine, price.UnitExalted, testRates, testNow); v.Price != "2 mirror" {
		t.Errorf("price without a currency name %q", v.Price)
	}
}

// The estimator's comparison (Listing.Cmp) is used when present; otherwise
// the listing is compared on hover.
func TestTooltipUsesListingCmp(t *testing.T) {
	calls := 0
	spy := func(mine, theirs *price.ItemSummary) price.Comparison {
		calls++
		return price.Comparison{Match: 0.5}
	}
	e := tipEntry
	c := tipComparison()
	e.Cmp = &c
	if v := tooltipFor(spy, e, tipMine, price.UnitExalted, testRates, testNow); calls != 0 || v.Match != "61% match" {
		t.Errorf("calls %d match %q", calls, v.Match)
	}
	e.Cmp = nil
	if v := tooltipFor(spy, e, tipMine, price.UnitExalted, testRates, testNow); calls != 1 || v.Match != "50% match" {
		t.Errorf("calls %d match %q", calls, v.Match)
	}
	if tooltipFor(spy, e, nil, price.UnitExalted, testRates, testNow); calls != 1 {
		t.Error("compare called without mine")
	}
}

func TestTooltipAge(t *testing.T) {
	e := tipEntry
	e.Indexed = testNow.Add(-10 * time.Second)
	if v := buildTooltip(e, tipMine, price.Comparison{}, true, price.UnitExalted, testRates, testNow); v.Info != "Topaz Ring, level 82, listed just now" {
		t.Errorf("%q", v.Info)
	}
	e.Indexed = time.Time{}
	it := *tipItem
	it.Quality, it.Corrupted = 20, true
	e.Item = &it
	if v := buildTooltip(e, tipMine, price.Comparison{}, true, price.UnitExalted, testRates, testNow); v.Info != "Topaz Ring, level 82, 20% quality, corrupted" {
		t.Errorf("%q", v.Info)
	}
}

func TestPNGAllowed(t *testing.T) {
	tests := []struct {
		png, backend string
		want         bool
	}{
		{"", "", true}, {"", "wayland", true},
		{"/x.png", "broadway", true},
		{"/x.png", "", false}, {"/x.png", "wayland", false}, {"/x.png", "x11,broadway", false},
	}
	for _, tt := range tests {
		if got := pngAllowed(tt.png, tt.backend); got != tt.want {
			t.Errorf("pngAllowed(%q,%q) = %v, want %v", tt.png, tt.backend, got, tt.want)
		}
	}
}
