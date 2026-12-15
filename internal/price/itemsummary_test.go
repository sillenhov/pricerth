package price

import (
	"encoding/json"
	"os"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

func fetchedItem(t *testing.T, i int) trade.ItemDetails {
	t.Helper()
	b, err := os.ReadFile("../trade/testdata/fetch_helmets.json")
	if err != nil {
		t.Fatal(err)
	}
	var resp trade.FetchResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Result[i].Item
}

func propValue(s *ItemSummary, name string) (float64, bool) {
	for _, p := range s.Props {
		if p.Name == name {
			return p.Value, true
		}
	}
	return 0, false
}

var summaryMatcher = fakeMatcher{
	"26% increased Energy Shield": {ID: "explicit.stat_4015621042", Category: "explicit", Value: 26},
	"+14 to maximum Life":         {ID: "explicit.stat_3299347043", Category: "explicit", Value: 14},
	"10% reduced Light Radius":    {ID: "explicit.stat_1263695895", Category: "explicit", Value: -10, Negated: true},
	"+82 to Armour":               {ID: "explicit.stat_809229260", Category: "explicit", Value: 82},
	"+35% to Fire Resistance":     {ID: "explicit.stat_3372524247", Category: "explicit", Value: 35},
}

func TestListedItemSummary(t *testing.T) {
	d := fetchedItem(t, 0)
	s := listedItemSummary(d, summaryMatcher)
	if s.BaseType != "Wicker Tiara" || s.Name != "Vortex Peak" || s.Rarity != "Rare" || s.ItemLevel != 21 {
		t.Errorf("summary = %+v", s)
	}
	if v, ok := propValue(s, "Energy Shield"); !ok || v != 37 {
		t.Errorf("props = %+v", s.Props)
	}
	if _, ok := propValue(s, "Helmet"); ok {
		t.Errorf("valueless property kept: %+v", s.Props)
	}
	want := ItemMod{Text: "26% increased Energy Shield", Domain: "explicit", StatID: "explicit.stat_4015621042", Value: 26, Tier: "P6", Affix: "P"}
	if len(s.Mods) != 7 || s.Mods[0] != want {
		t.Fatalf("mods[0] = %+v of %d, want %+v", s.Mods[0], len(s.Mods), want)
	}
	// Unmatched by the matcher: the number in the text, the hash as id.
	if m := s.Mods[1]; m.Text != "+69 to Accuracy Rating" || m.Value != 69 || m.StatID != "explicit.stat_803737631" || m.Tier != "P8" {
		t.Errorf("mods[1] = %+v", m)
	}
}

func TestListedItemStringMods(t *testing.T) {
	d := fetchedItem(t, 0)
	var plain []trade.ItemMod
	for _, m := range d.Mods["explicitMods"] {
		plain = append(plain, trade.ItemMod{Description: m.Description})
	}
	d.Mods = map[string][]trade.ItemMod{"explicitMods": plain}
	s := listedItemSummary(d, summaryMatcher)
	if len(s.Mods) != 7 {
		t.Fatalf("mods = %+v", s.Mods)
	}
	if s.Mods[0].StatID != "explicit.stat_4015621042" || s.Mods[2].StatID != "explicit.stat_3299347043" || s.Mods[2].Value != 14 || s.Mods[0].Tier != "" {
		t.Errorf("mods = %+v", s.Mods)
	}
	// Fewer hashes than mods and no hashes at all: no panic, matcher id or none.
	d.Extended.Hashes = map[string][]string{"explicit": {"explicit.stat_4015621042"}}
	s = listedItemSummary(d, summaryMatcher)
	if s.Mods[0].StatID != "explicit.stat_4015621042" || s.Mods[1].StatID != "" {
		t.Errorf("short hashes: %+v", s.Mods[:2])
	}
	d.Extended.Hashes = nil
	if s = listedItemSummary(d, summaryMatcher); s.Mods[2].StatID != "explicit.stat_3299347043" {
		t.Errorf("matcher id fallback: %+v", s.Mods[2])
	}
}

func TestListedItemReducedNegated(t *testing.T) {
	d := trade.ItemDetails{BaseType: "Wicker Tiara", Rarity: "Rare", Mods: map[string][]trade.ItemMod{
		"explicitMods": {{Description: "10% reduced [LightRadius|Light Radius]", Domain: "explicit", Hash: "stat.explicit.stat_1263695895"}},
	}}
	s := listedItemSummary(d, fakeMatcher{"10% reduced Light Radius": {ID: "explicit.stat_1263695895", Value: -10, Negated: true}})
	if len(s.Mods) != 1 || s.Mods[0].Value != -10 || s.Mods[0].Text != "10% reduced Light Radius" {
		t.Errorf("mods = %+v", s.Mods)
	}
	// A matcher id that differs from the hash: the plain number.
	s = listedItemSummary(d, fakeMatcher{"10% reduced Light Radius": {ID: "explicit.stat_999", Value: -10}})
	if s.Mods[0].Value != 10 || s.Mods[0].StatID != "explicit.stat_1263695895" {
		t.Errorf("differing id: %+v", s.Mods[0])
	}
}

func TestListedItemDPS(t *testing.T) {
	d := trade.ItemDetails{BaseType: "Heavy Bow", Rarity: "Rare", Properties: []trade.ItemProperty{
		{Name: "Bow"},
		{Name: "[Quality|Quality]", Values: []trade.PropertyValue{{Text: "+20%"}}},
		{Name: "[Physical|Physical] Damage", Values: []trade.PropertyValue{{Text: "39-72"}}},
		{Name: "Elemental Damage", Values: []trade.PropertyValue{{Text: "10-20"}, {Text: "1-5"}}},
		{Name: "Attacks per Second", Values: []trade.PropertyValue{{Text: "1.2"}}},
	}}
	s := listedItemSummary(d, nil)
	for name, want := range map[string]float64{"Physical Damage": 55.5, "Elemental Damage": 18, "Attacks per Second": 1.2,
		PropPhysicalDPS: 66.6, PropElementalDPS: 21.6, PropTotalDPS: 88.2} {
		if v, ok := propValue(s, name); !ok || !near(v, want) {
			t.Errorf("%s = %v (%v), want %v; props %+v", name, v, ok, want, s.Props)
		}
	}
	if s.Quality != 20 {
		t.Errorf("quality = %d", s.Quality)
	}
	if _, ok := propValue(s, "Quality"); ok {
		t.Error("quality listed as a property")
	}
}

func TestMineSummary(t *testing.T) {
	it := rareHelmet()
	it.Quality, it.ItemLevel, it.Corrupted = 12, 74, true
	it.Properties = map[string]float64{"Armour": 400, "Energy Shield": 90}
	it.Mods = append(it.Mods, parser.Mod{Type: parser.ModImplicit, Text: "unmatched 12 and 14", Values: []float64{12, 14}})
	s := mineSummary(it, summaryMatcher)
	if s.Name != "Gale Halo" || s.BaseType != "Archon Crown" || s.Rarity != "Rare" || s.ItemLevel != 74 || s.Quality != 12 || !s.Corrupted {
		t.Errorf("summary = %+v", s)
	}
	want := []ItemMod{
		{Text: "+82 to Armour", Domain: "explicit", StatID: "explicit.stat_809229260", Value: 82, Tier: "P2", Affix: "P"},
		{Text: "+35% to Fire Resistance", Domain: "explicit", StatID: "explicit.stat_3372524247", Value: 35, Tier: "S3", Affix: "S"},
	}
	var got []ItemMod
	for _, m := range s.Mods {
		if m.Text == "+82 to Armour" || m.Text == "+35% to Fire Resistance" {
			got = append(got, m)
		}
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("mods = %+v", s.Mods)
	}
	if last := s.Mods[len(s.Mods)-1]; last.Text != "unmatched 12 and 14" || last.StatID != "" || last.Value != 13 || last.Domain != "implicit" {
		t.Errorf("unmatched = %+v", last)
	}
	if v, _ := propValue(s, "Armour"); v != 400 {
		t.Errorf("props = %+v", s.Props)
	}
	// The same property order on both sides.
	if len(s.Props) != 2 || s.Props[0].Name != "Armour" || s.Props[1].Name != "Energy Shield" {
		t.Errorf("props = %+v", s.Props)
	}
	// Without a matcher everything is unmatched: still summarised.
	if s := mineSummary(it, nil); len(s.Mods) != 4 || s.Mods[0].StatID != "" {
		t.Errorf("no matcher: %+v", s.Mods)
	}
}

func TestMineSummaryDPS(t *testing.T) {
	it := &parser.Item{Rarity: parser.RarityRare, BaseType: "Heavy Bow", Properties: map[string]float64{
		"Physical Damage": 55.5, "Attacks per Second": 1.2}}
	s := mineSummary(it, stats.Matcher(nil))
	if v, _ := propValue(s, PropPhysicalDPS); !near(v, 66.6) {
		t.Errorf("props = %+v", s.Props)
	}
	if _, ok := propValue(s, PropElementalDPS); ok {
		t.Errorf("elemental DPS without elemental damage: %+v", s.Props)
	}
	if v, _ := propValue(s, PropTotalDPS); !near(v, 66.6) {
		t.Errorf("total DPS: %+v", s.Props)
	}
}

func TestMineSummaryNameOnlyForRareAndUnique(t *testing.T) {
	for r, want := range map[parser.Rarity]string{
		parser.RarityNormal: "", parser.RarityMagic: "", parser.RarityRare: "Gale Halo", parser.RarityUnique: "Gale Halo"} {
		s := mineSummary(&parser.Item{Rarity: r, Name: "Gale Halo", BaseType: "Archon Crown"}, nil)
		if s.Name != want {
			t.Errorf("%s: Name = %q, want %q", r, s.Name, want)
		}
	}
}

func TestSummaryRolesAndSlots(t *testing.T) {
	it := rareHelmet()
	it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixSuffix, Tier: 4, Text: "20% increased Light Radius", Values: []float64{20}},
		parser.Mod{Type: parser.ModExplicit, Affix: parser.AffixPrefix, Tier: 1, Text: "+1 to Level of all Projectile Skills", Values: []float64{1}})
	s := mineSummary(it, summaryMatcher)
	if !s.SlotsKnown || s.OpenPrefixes != 0 || s.OpenSuffixes != 1 {
		t.Errorf("slots = %d P %d S known %v", s.OpenPrefixes, s.OpenSuffixes, s.SlotsKnown)
	}
	roles := map[string]modvalue.Role{}
	affix := map[string]string{}
	for _, m := range s.Mods {
		roles[m.Text], affix[m.Text] = m.Role, m.Affix
	}
	if roles["20% increased Light Radius"] != modvalue.Trash || roles["+1 to Level of all Projectile Skills"] != modvalue.Key || roles["+82 to Armour"] != modvalue.Normal {
		t.Errorf("roles = %v", roles)
	}
	if affix["+82 to Armour"] != "P" || affix["+35% to Fire Resistance"] != "S" {
		t.Errorf("affixes = %v", affix)
	}
	// Custom rules: Light Radius is normal again and the open slot value is kept.
	rules, _ := modvalue.New(nil, nil, []string{"#% increased Light Radius"}, 0.8)
	s = mineSummaryWith(it, summaryMatcher, rules)
	if s.OpenSlotValue != 0.8 || s.Mods[len(s.Mods)-2].Role != modvalue.Normal {
		t.Errorf("custom rules: %+v", s)
	}

	// No advanced headers: no slots, roles still apply.
	plain := rareHelmet()
	plain.Advanced = false
	plain.Mods = []parser.Mod{{Type: parser.ModExplicit, Text: "20% increased Light Radius", Values: []float64{20}}}
	if s := mineSummary(plain, nil); s.SlotsKnown || s.Mods[0].Role != modvalue.Trash || s.Mods[0].Affix != "" {
		t.Errorf("plain copy: %+v", s)
	}
	// Unique items: unknown.
	uniq := rareHelmet()
	uniq.Rarity = parser.RarityUnique
	if s := mineSummary(uniq, nil); s.SlotsKnown {
		t.Errorf("unique slots known")
	}

	// The fetched fixture item: its lines merge six affixes (3 prefixes, 3 suffixes).
	d := fetchedItem(t, 0)
	l := listedItemSummaryWith(d, summaryMatcher, nil, "Helmets")
	if !l.SlotsKnown || l.OpenPrefixes != 0 || l.OpenSuffixes != 0 {
		t.Errorf("fixture slots = %d P %d S known %v", l.OpenPrefixes, l.OpenSuffixes, l.SlotsKnown)
	}
	if l.Mods[0].Affix != "P" || l.Mods[4].Affix != "S" {
		t.Errorf("fixture affixes = %+v", l.Mods)
	}
	if l.Mods[6].Text != "5% increased Light Radius" || l.Mods[6].Role != modvalue.Trash {
		t.Errorf("fixture light radius = %+v", l.Mods[6])
	}
	// Synthetic item with open slots, and one without tier info.
	d2 := trade.ItemDetails{BaseType: "Archon Crown", Rarity: "Rare", Mods: map[string][]trade.ItemMod{"explicitMods": {
		{Description: "+14 to maximum Life", Domain: "explicit", Hash: "stat.explicit.stat_3299347043", Tier: "P3", Affixes: []trade.ModAffix{{Name: "A", Tier: "P3"}}},
		{Description: "+8% to Fire Resistance", Domain: "explicit", Hash: "stat.explicit.stat_1", Tier: "S1", Affixes: []trade.ModAffix{{Name: "B", Tier: "S1"}}},
	}}}
	if l := listedItemSummaryWith(d2, nil, nil, "Helmets"); !l.SlotsKnown || l.OpenPrefixes != 2 || l.OpenSuffixes != 2 {
		t.Errorf("synthetic slots = %+v", l)
	}
	d2.Mods["explicitMods"] = append(d2.Mods["explicitMods"], trade.ItemMod{Description: "+1 to Level"})
	if l := listedItemSummaryWith(d2, nil, nil, "Helmets"); l.SlotsKnown {
		t.Errorf("slots known without tiers: %+v", l)
	}
	if l := listedItemSummaryWith(d2, nil, nil, ""); l.SlotsKnown {
		t.Errorf("slots known without a class")
	}
}

func TestSlotsCountAffixesNotLines(t *testing.T) {
	for file, want := range map[string][2]int{
		"gear_Gale_Halo.txt":  {1, 0}, // "Hallowed" is one hybrid prefix (Armour + Energy Shield)
		"gear_Agony_Hand.txt": {2, 0},
	} {
		b, err := os.ReadFile("../parser/testdata/clipboard/game/" + file)
		if err != nil {
			t.Fatal(err)
		}
		it, err := parser.Parse(string(b))
		if err != nil {
			t.Fatal(err)
		}
		s := mineSummary(it, nil)
		if !s.SlotsKnown || s.OpenPrefixes != want[0] || s.OpenSuffixes != want[1] {
			t.Errorf("%s: open %dP %dS (known %v), want %dP %dS", file, s.OpenPrefixes, s.OpenSuffixes, s.SlotsKnown, want[0], want[1])
		}
	}
}
