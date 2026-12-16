package price

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"pricerth/internal/trade"
)

// inPropsOf is the InProps flag of each line of s by its text.
func inPropsOf(s *ItemSummary) map[string]bool {
	out := map[string]bool{}
	for _, m := range s.Mods {
		out[m.Text] = m.InProps
	}
	return out
}

// checkInProps checks the flag of each line in want, and that s has them.
func checkInProps(t *testing.T, what string, s *ItemSummary, want map[string]bool) {
	t.Helper()
	got := inPropsOf(s)
	for text, w := range want {
		g, ok := got[text]
		if !ok {
			t.Errorf("%s: no line %q in %v", what, text, got)
			continue
		}
		if g != w {
			t.Errorf("%s: %q InProps %v, want %v", what, text, g, w)
		}
	}
}

// A line whose effect is already in a compared property — an armour's local defence line, a
// DPS-priced weapon's local damage or attack speed line — is InProps, on the user's item and on
// a listed one.
func TestInPropsArmour(t *testing.T) {
	want := map[string]bool{
		"+31 to Armour": true, "+9 to maximum Energy Shield": true, "32% increased Armour and Energy Shield": true,
		"38% increased Armour and Energy Shield": true,
		"+209 to maximum Life":                   false, "+21% to Cold Resistance": false,
	}
	item := parseFixture(t, "body_dread_pelt.txt")
	checkInProps(t, "Dread Pelt", mineSummaryWith(item, nil, nil), want)

	var mods []trade.ItemMod
	for text := range want {
		mods = append(mods, trade.ItemMod{Description: text, Domain: "explicit"})
	}
	d := trade.ItemDetails{BaseType: "Wolfskin Mantle", Rarity: "Rare", Properties: []trade.ItemProperty{
		{Name: "[Armour]", Values: []trade.PropertyValue{{Text: "517"}}},
		{Name: "[EnergyShield|Energy Shield]", Values: []trade.PropertyValue{{Text: "145"}}},
	}, Mods: map[string][]trade.ItemMod{"explicitMods": mods}}
	checkInProps(t, "listed Dread Pelt", listedItemSummaryWith(d, nil, nil, "Body Armours"), want)
}

func TestInPropsWeapon(t *testing.T) {
	item := parseFixture(t, "bow_plague_thunder.txt")
	s := mineSummaryWith(item, nil, nil)
	if _, weapon := itemKind(s, item.Class); !weapon {
		t.Fatalf("the bow is not priced by its DPS: %+v", s.Props)
	}
	checkInProps(t, "Plague Thunder", s, map[string]bool{
		"Adds 23 to 34 Physical Damage": true, "125% increased Physical Damage": true, "61% increased Physical Damage": true,
		"13% increased Attack Speed": true, "18% increased Physical Damage": true, // the rune's
		"+148 to Accuracy Rating":                    false, // the hybrid's accuracy line is its own line
		"Companions have 17% increased Attack Speed": false, "+22 to Dexterity": false, "+2 to Level of all Attack Skills": false,
	})
}

func TestInPropsRing(t *testing.T) {
	s := mineSummaryWith(parseFixture(t, "ring_skull_whorl.txt"), nil, nil)
	for _, m := range s.Mods {
		if m.InProps {
			t.Errorf("ring: %q is InProps", m.Text)
		}
	}
	if len(s.Mods) != 7 {
		t.Errorf("%d lines", len(s.Mods))
	}
}

// Merged lines are InProps when every part is.
func TestInPropsMerged(t *testing.T) {
	a := ItemMod{Text: "32% increased Armour and Energy Shield", Domain: "explicit", StatID: "explicit.stat_3321629045", Value: 32, InProps: true}
	b := a
	b.Text, b.Value = "38% increased Armour and Energy Shield", 38
	if m := mergeLines([]ItemMod{a, b}); !m.InProps {
		t.Errorf("both InProps: %+v", m)
	}
	b.InProps = false
	if m := mergeLines([]ItemMod{a, b}); m.InProps {
		t.Errorf("one InProps: %+v", m)
	}
}

// The counts skip InProps lines and count the priced properties instead:
// an armour pair that differs only in Armour reads 1 worse, not 0; with
// the Armour line lower as well, still 1 worse, not 2. A weapon: Total DPS.
func TestInPropsCounts(t *testing.T) {
	mine := mineSummaryWith(parseFixture(t, "body_dread_pelt.txt"), nil, nil)
	lower := func(s *ItemSummary, prop string, by float64) *ItemSummary {
		c := *s
		c.Props = append([]ItemProp(nil), s.Props...)
		for i := range c.Props {
			if c.Props[i].Name == prop {
				c.Props[i].Value -= by
			}
		}
		c.Mods = append([]ItemMod(nil), s.Mods...)
		return &c
	}
	theirs := lower(mine, "Armour", 75)
	c := compareIn("Body Armours", mine, theirs)
	if c.Worse != 1 || c.Better != 0 || c.Missing != 0 || c.Extra != 0 {
		t.Errorf("Armour 75 lower: better %d, worse %d, missing %d, extra %d; want 1 worse", c.Better, c.Worse, c.Missing, c.Extra)
	}
	for i, m := range theirs.Mods {
		if m.Text == "+31 to Armour" {
			theirs.Mods[i].Text, theirs.Mods[i].Value = "+20 to Armour", 20
		}
	}
	c = compareIn("Body Armours", mine, theirs)
	if c.Worse != 1 || c.Better != 0 {
		t.Errorf("Armour and its line lower: better %d, worse %d; want 1 worse", c.Better, c.Worse)
	}
	// The InProps rows are still in Mods, marked.
	marked := 0
	for _, d := range c.Mods {
		if d.InProps() {
			marked++
		}
	}
	if marked != 3 { // "+# to Armour", "+# to maximum Energy Shield", the two "% increased Armour and Energy Shield" merged
		t.Errorf("%d InProps rows: %+v", marked, c.Mods)
	}
	// Energy Shield higher: 1 better.
	c = compareIn("Body Armours", mine, lower(mine, "Energy Shield", -40))
	if c.Better != 1 || c.Worse != 0 {
		t.Errorf("ES higher: better %d, worse %d", c.Better, c.Worse)
	}
	// A weapon: its Total DPS counts, its local lines do not.
	bow := mineSummaryWith(parseFixture(t, "bow_plague_thunder.txt"), nil, nil)
	c = compareIn("Bows", bow, lower(bow, PropTotalDPS, 50))
	if c.Worse != 1 || c.Better != 0 {
		t.Errorf("bow DPS lower: better %d, worse %d", c.Better, c.Worse)
	}
	// Item Level and Quality are not counted.
	ilvl := lower(mine, "Armour", 0)
	ilvl.ItemLevel--
	if c := compareIn("Body Armours", mine, ilvl); c.Better+c.Worse+c.Missing+c.Extra != 0 {
		t.Errorf("item level: %+v", c)
	}
}

// --json and the result cache: the field is "in_props", left out when false.
func TestInPropsJSON(t *testing.T) {
	b, err := json.Marshal([]ItemMod{{Text: "+31 to Armour", InProps: true}, {Text: "+209 to maximum Life"}})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Count(s, `"in_props":true`) != 1 || strings.Contains(s, `"in_props":false`) {
		t.Errorf("%s", b)
	}
}

// A cached listing summarised by an older build carries no InProps: the
// current build's flags are set when the listings are taken from the cache
// (withCurrentRoles), on a copy.
func TestInPropsCachedListing(t *testing.T) {
	cached := &ItemSummary{BaseType: "Wolfskin Mantle", Rarity: "Rare", Props: []ItemProp{{"Armour", 517}},
		Mods: []ItemMod{{Text: "+31 to Armour", Domain: "explicit"}, {Text: "+209 to maximum Life", Domain: "explicit"}}}
	r := &runner{item: parseFixture(t, "body_dread_pelt.txt")}
	got := r.withCurrentRoles([]listing{{ID: "a", Item: cached}})
	if m := got[0].Item.Mods; !m[0].InProps || m[1].InProps {
		t.Errorf("current flags: %+v", m)
	}
	if cached.Mods[0].InProps {
		t.Error("the cached item was changed")
	}
}

// A listed weapon (a recorded fetch result, the trade site's own markup and domains) marks its
// local damage and attack-speed lines, not the companions' attack speed or its other lines.
func TestInPropsListedWeapon(t *testing.T) {
	b, err := os.ReadFile("testdata/quality_listings.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp trade.FetchResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	for _, r := range resp.Result {
		if r.Item.BaseType != "Obliterator Bow" {
			continue
		}
		s := listedItemSummaryWith(r.Item, nil, nil, "Bows")
		if _, weapon := itemKind(s, "Bows"); !weapon {
			t.Fatalf("the listed bow is not priced by its DPS: %+v", s.Props)
		}
		checkInProps(t, "listed Obliterator Bow", s, map[string]bool{
			"118% increased Physical Damage": true, "Adds 68 to 124 Fire Damage": true, "Adds 17 to 28 Physical Damage": true,
			"16% increased Attack Speed": true, "Companions have 18% increased Attack Speed": false,
			"+19% to Critical Damage Bonus": false, "Grants 5 Life per Enemy Hit": false,
		})
		return
	}
	t.Fatal("no Obliterator Bow in the recorded listings")
}

// armourWith is a rare body armour with props and lines (each line an
// explicit prefix of its own, its value the line's first number).
func armourWith(props []ItemProp, lines ...string) *ItemSummary {
	s := &ItemSummary{Rarity: "Rare", BaseType: "Plate Vest", Props: props}
	for _, l := range lines {
		s.Mods = append(s.Mods, ItemMod{Text: l, Domain: "explicit", Value: numbersIn(l)[0], Tier: "P1", Affix: "P"})
	}
	markLines(s, "Body Armours")
	return s
}

// A priced property only the listing has (the user's armour has no Energy Shield, the listing
// 120) counts as Extra, once: its local line (an extra row, InProps on the listing's side) is
// not counted.
func TestInPropsExtraProperty(t *testing.T) {
	mine := armourWith([]ItemProp{{"Armour", 500}}, "+31 to Armour", "+80 to maximum Life")
	theirs := armourWith([]ItemProp{{"Armour", 500}, {"Energy Shield", 120}}, "+31 to Armour", "+80 to maximum Life", "+60 to maximum Energy Shield")
	c := compareIn("Body Armours", mine, theirs)
	if c.Extra != 1 || c.Better != 0 || c.Worse != 0 || c.Missing != 0 {
		t.Errorf("listing with Energy Shield: better %d, worse %d, missing %d, extra %d; want 1 extra", c.Better, c.Worse, c.Missing, c.Extra)
	}
	for _, d := range c.Mods {
		if d.Kind == DiffExtra && !d.InProps() {
			t.Errorf("the listing's extra local line is not InProps: %+v", d)
		}
	}
}

// A priced property the listing lacks (an Armour and Energy Shield item against an
// Energy-Shield-only listing) counts as Missing, once.
func TestInPropsMissingProperty(t *testing.T) {
	mine := armourWith([]ItemProp{{"Armour", 300}, {"Energy Shield", 120}}, "+31 to Armour", "+60 to maximum Energy Shield", "+80 to maximum Life")
	theirs := armourWith([]ItemProp{{"Energy Shield", 120}}, "+60 to maximum Energy Shield", "+80 to maximum Life")
	c := compareIn("Body Armours", mine, theirs)
	if c.Missing != 1 || c.Better != 0 || c.Worse != 0 || c.Extra != 0 {
		t.Errorf("listing without Armour: better %d, worse %d, missing %d, extra %d; want 1 missing", c.Better, c.Worse, c.Missing, c.Extra)
	}
}
