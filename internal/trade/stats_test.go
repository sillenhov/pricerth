package trade

import (
	"encoding/json"
	"strings"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/stats"
)

func groupIDs(groups []StatGroup) map[string][]string {
	out := map[string][]string{}
	for _, g := range groups {
		for _, f := range g.Filters {
			out[g.Type] = append(out[g.Type], f.ID)
		}
	}
	return out
}

func filterByID(groups []StatGroup, id string) *StatFilter {
	for _, g := range groups {
		for i := range g.Filters {
			if g.Filters[i].ID == id {
				return &g.Filters[i]
			}
		}
	}
	return nil
}

func TestEleResPseudo(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	ring := func(mods ...parser.Mod) *parser.Item {
		return &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Sapphire Ring", Mods: mods}
	}

	// Three resistances (one fractured) are one required total.
	groups, unmatched, _ := statGroups(ring(
		tiered(E, S, "", 3, "+36% to Fire Resistance"),
		tiered(parser.ModFractured, S, "", 4, "+40% to Cold Resistance"),
		tiered(E, S, "", 5, "+38% to Lightning Resistance"),
	), testMatcher, strictStats, false)
	if ids := groupIDs(groups); len(ids["and"]) != 1 || ids["and"][0] != PseudoEleRes || len(ids["count"]) != 0 || len(unmatched) != 0 {
		t.Errorf("three resistances: %v, unmatched %v", ids, unmatched)
	}
	if f := filterByID(groups, PseudoEleRes); f == nil || *f.Value.Min != 103 { // 114 × 0.9 = 102.6
		t.Errorf("total filter = %+v", f)
	}

	// Only weak resistance tiers: filler, skipped.
	groups, _, sum := statGroups(ring(
		tiered(E, S, "", 7, "+9% to Fire Resistance"),
		tiered(E, S, "", 8, "+12% to Cold Resistance"),
		tiered(E, S, "", 2, "+5 to Strength"),
	), testMatcher, strictStats, false)
	if filterByID(groups, PseudoEleRes) != nil || len(sum.Skipped) != 2 {
		t.Errorf("weak resistances: groups %v skipped %v", groupIDs(groups), sum.Skipped)
	}

	// A total that is not positive gives no filter.
	groups, _, _ = statGroups(ring(
		tiered(E, S, "", 2, "+9% to Fire Resistance"),
		mod(parser.ModImplicit, "-30% to Cold Resistance"),
	), testMatcher, strictStats, false)
	if filterByID(groups, PseudoEleRes) != nil {
		t.Errorf("non-positive total searched: %v", groupIDs(groups))
	}

	// Parts are recognised whatever their sign: a lone negative resistance
	// is part of the (non-positive) total, not a filter of its own.
	neg := fakeMatcher{"explicit|-10% to Fire Resistance": mt("explicit", "stat_3372524247", -10)}
	for k, v := range testMatcher {
		neg[k] = v
	}
	groups, unmatched, _ = statGroups(ring(
		tiered(E, S, "", 3, "-10% to Fire Resistance"),
		tiered(E, S, "", 2, "+5 to Strength"),
	), neg, strictStats, false)
	if ids := groupIDs(groups); filterByID(groups, "explicit.stat_3372524247") != nil || filterByID(groups, PseudoEleRes) != nil || len(unmatched) != 0 {
		t.Errorf("lone negative resistance: %v, unmatched %v", ids, unmatched)
	}
	// With a positive part it lowers the total.
	groups, _, _ = statGroups(ring(
		tiered(E, S, "", 3, "-10% to Fire Resistance"),
		tiered(E, S, "", 2, "+40% to Cold Resistance"),
	), neg, strictStats, false)
	if f := filterByID(groups, PseudoEleRes); f == nil || *f.Value.Min != 27 || filterByID(groups, "explicit.stat_3372524247") != nil { // 30 × 0.9
		t.Errorf("negative part: %v, total %+v", groupIDs(groups), f)
	}

	// Implicit / rune resistances alone are fixed by the base or swappable.
	groups, _, _ = statGroups(ring(
		mod(parser.ModImplicit, "+28% to Cold Resistance"),
		tiered(E, S, "", 2, "+5 to Strength"),
	), testMatcher, strictStats, false)
	if filterByID(groups, PseudoEleRes) != nil {
		t.Errorf("implicit-only resistance searched: %v", groupIDs(groups))
	}
}

func TestRelaxedStatGroups(t *testing.T) {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	item := &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityRare, BaseType: "Sandsworn Sandals", Mods: []parser.Mod{
		tiered(parser.ModFractured, P, "", 4, "+120 to maximum Life"),
		tiered(parser.ModFractured, P, "", 3, "+82 to Armour"),
		tiered(E, P, "", 1, "30% increased Movement Speed"),
		tiered(E, S, "", 3, "+5 to Strength"),
	}}
	m := fakeMatcher{"fractured|+82 to Armour": mt("fractured", "stat_809229260", 82)}
	for k, v := range testMatcher {
		m[k] = v
	}
	strict, _, _ := statGroups(item, m, strictStats, false)
	relaxed, _, _ := statGroups(item, m, relaxedStats, false)
	if s := groupIDs(strict); len(s["and"]) != 4 {
		t.Errorf("strict = %v, want all four required", s)
	}
	// Movement speed on boots is a key mod (a pseudo total): always required,
	// and not counted against the cap of 2, which still holds for the others
	// (the armour and the life total); the overflow joins the count group,
	// whose minimum drops by one.
	r := groupIDs(relaxed)
	if len(r["and"]) != 3 || r["and"][0] != "pseudo.pseudo_increased_movement_speed" || r["and"][1] != "fractured.stat_809229260" || r["and"][2] != "pseudo.pseudo_total_life" ||
		len(r["count"]) != 1 || r["count"][0] != "pseudo.pseudo_total_strength" {
		t.Fatalf("relaxed = %v", r)
	}
	if need := *relaxed[1].Value.Min; need != 1 {
		t.Errorf("relaxed count min = %v, want 1", need)
	}
	if f := filterByID(relaxed, "pseudo.pseudo_total_life"); *f.Value.Min != 104 { // (120 + 2 × 5 Strength) × 0.8
		t.Errorf("relaxed bound = %v", *f.Value.Min)
	}
	if f := filterByID(relaxed, "pseudo.pseudo_increased_movement_speed"); *f.Value.Min != 27 { // key: 30 × 0.9, not × 0.8
		t.Errorf("relaxed key bound = %v", *f.Value.Min)
	}

	// The count minimum never drops below 1.
	one := &parser.Item{Class: "Rings", Mods: []parser.Mod{mod(E, "+5 to Strength")}}
	g, _, _ := statGroups(one, testMatcher, relaxedStats, false)
	if len(g) != 1 || g[0].Type != "count" || *g[0].Value.Min != 1 {
		t.Errorf("single mod relaxed = %+v", g)
	}
}

func TestStatBoundFactor(t *testing.T) {
	for _, c := range []struct{ in, factor, want float64 }{
		{120, 0.8, 96}, {49, 0.8, 39}, {-35, 0.8, -28}, {1.5, 0.8, 1.2}, {2, 0.8, 2},
	} {
		if got := statBound(c.in, c.factor); got != c.want {
			t.Errorf("statBound(%v, %v) = %v, want %v", c.in, c.factor, got, c.want)
		}
	}
}

// TestLocalDefenceStats pins which trade stats count as an armour item's own
// defences (left to the equipment_filters totals). testdata/defence_stats.json
// is every explicit / fractured / desecrated / crafted / enchant / rune /
// implicit stat of the 1.0 stats list whose text mentions Armour, Evasion or
// Energy Shield.
func TestLocalDefenceStats(t *testing.T) {
	var entries []struct{ ID, Text string }
	if err := json.Unmarshal(readTestdata(t, "defence_stats.json"), &entries); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{} // stat id without category -> text
	for _, e := range entries {
		if isLocalDefence(stats.Match{ID: e.ID, Text: e.Text}) {
			_, id, _ := strings.Cut(e.ID, ".")
			got[id] = e.Text
		}
	}
	want := map[string]string{
		"stat_3484657501": "# to Armour (Local)",
		"stat_809229260":  "# to Armour",
		"stat_53045048":   "# to Evasion Rating (Local)",
		"stat_2144192055": "# to Evasion Rating",
		"stat_4052037485": "# to maximum Energy Shield (Local)",
		"stat_3489782002": "# to maximum Energy Shield",
		"stat_1062208444": "#% increased Armour (Local)",
		"stat_2866361420": "#% increased Armour",
		"stat_124859000":  "#% increased Evasion Rating (Local)",
		"stat_2106365538": "#% increased Evasion Rating",
		"stat_4015621042": "#% increased Energy Shield",
		"stat_2451402625": "#% increased Armour and Evasion",
		"stat_3321629045": "#% increased Armour and Energy Shield",
		"stat_1999113824": "#% increased Evasion and Energy Shield",
		"stat_3523867985": "#% increased Armour, Evasion and Energy Shield",
	}
	for id, text := range want {
		if got[id] != text {
			t.Errorf("%s %q: not treated as local defence (got %q)", id, text, got[id])
		}
	}
	for id, text := range got {
		if _, ok := want[id]; !ok {
			t.Errorf("%s %q: unexpectedly treated as local defence", id, text)
		}
	}
}

// Local defence mods on armour are covered by the defence totals; elsewhere,
// or without a total to cover them, they stay stat filters.
func TestLocalDefenceLeftToTotals(t *testing.T) {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	m := fakeMatcher{
		"explicit|110% increased Energy Shield":           mtt("explicit", "stat_4015621042", "#% increased Energy Shield", 110),
		"explicit|+40 to maximum Energy Shield":           mtt("explicit", "stat_4052037485", "# to maximum Energy Shield (Local)", 40),
		"fractured|+60 to Armour":                         mtt("fractured", "stat_3484657501", "# to Armour (Local)", 60),
		"explicit|+31 to maximum Energy Shield":           mtt("explicit", "stat_3489782002", "# to maximum Energy Shield", 31),
		"explicit|+30 to Intelligence":                    mtt("explicit", "stat_328541901", "# to Intelligence", 30),
		"explicit|25% increased Armour and Energy Shield": mtt("explicit", "stat_3321629045", "#% increased Armour and Energy Shield", 25),
	}
	helmet := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, BaseType: "Archon Crown", ItemLevel: 82,
		Properties: map[string]float64{"Energy Shield": 349, "Armour": 70},
		Mods: []parser.Mod{
			tiered(E, P, "", 1, "110% increased Energy Shield"),
			tiered(E, P, "", 2, "+40 to maximum Energy Shield"),
			tiered(parser.ModFractured, P, "", 3, "+60 to Armour"),
			tiered(E, P, "", 3, "25% increased Armour and Energy Shield"),
			tiered(E, S, "", 2, "+30 to Intelligence"),
		}}
	p := BuildQuery(helmet, m, fakeGame{})
	if ids := groupIDs(p.Search.Query.Stats); len(ids["and"]) != 1 || ids["and"][0] != "pseudo.pseudo_total_intelligence" || len(ids["count"]) != 0 {
		t.Errorf("helmet stats = %v", ids)
	}
	if len(p.Mods.Defence) != 4 || len(p.Unmatched) != 0 {
		t.Errorf("helmet summary = %+v, unmatched %v", p.Mods, p.Unmatched)
	}
	eq := p.Search.Query.Filters[GroupEquipment]
	if eq == nil || *eq.Filters["es"].Min != 314 || *eq.Filters["ar"].Min != 63 || len(eq.Filters) != 2 { // 349 × 0.9, 70 × 0.9
		t.Fatalf("helmet defence filters = %+v", eq)
	}
	// The relaxed retry asks for 80 % of the totals.
	if r := p.Relaxed.Query.Filters[GroupEquipment]; *r.Filters["es"].Min != 279 || *r.Filters["ar"].Min != 56 {
		t.Errorf("relaxed defence filters = %+v", r)
	}

	// Without displayed defences there is no total: the mods stay stats.
	noProps := *helmet
	noProps.Properties = nil
	p = BuildQuery(&noProps, m, fakeGame{})
	if p.Search.Query.Filters[GroupEquipment] != nil || len(p.Mods.Defence) != 0 ||
		filterByID(p.Search.Query.Stats, "explicit.stat_4015621042") == nil || filterByID(p.Search.Query.Stats, "fractured.stat_3484657501") == nil {
		t.Errorf("no properties: stats %v, summary %+v", groupIDs(p.Search.Query.Stats), p.Mods)
	}

	// Only defence mods: the totals are the value filters, so the item is
	// searched by its item level band and has a relaxed retry.
	defOnly := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, BaseType: "Archon Crown", ItemLevel: 84,
		Properties: map[string]float64{"Energy Shield": 349},
		Mods:       []parser.Mod{tiered(E, P, "", 1, "110% increased Energy Shield"), tiered(E, P, "", 2, "+40 to maximum Energy Shield")}}
	p = BuildQuery(defOnly, m, fakeGame{})
	if ilvl := p.Search.Query.Filters[GroupType].Filters["ilvl"]; len(p.Search.Query.Stats) != 0 || *ilvl.Min != 82 || p.Relaxed == nil {
		t.Errorf("defence only: stats %v, ilvl %v, relaxed %v", groupIDs(p.Search.Query.Stats), *ilvl.Min, p.Relaxed)
	}

	// A normal base's defences come from its type and quality, which the
	// search already pins: no defence filters.
	base := &parser.Item{Class: "Helmets", Rarity: parser.RarityNormal, BaseType: "Archon Crown", ItemLevel: 82,
		Properties: map[string]float64{"Energy Shield": 120}}
	if p = BuildQuery(base, m, fakeGame{}); p.Search.Query.Filters[GroupEquipment] != nil {
		t.Errorf("normal base: equipment filters %+v", p.Search.Query.Filters[GroupEquipment])
	}

	// Maximum Energy Shield on a ring is a global stat, not a defence total.
	ring := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, BaseType: "Sapphire Ring", ItemLevel: 82,
		Properties: map[string]float64{"Energy Shield": 31},
		Mods:       []parser.Mod{tiered(E, P, "", 2, "+31 to maximum Energy Shield")}}
	p = BuildQuery(ring, m, fakeGame{})
	if p.Search.Query.Filters[GroupEquipment] != nil || filterByID(p.Search.Query.Stats, "pseudo.pseudo_total_energy_shield") == nil {
		t.Errorf("ring: filters %+v, stats %v", p.Search.Query.Filters, groupIDs(p.Search.Query.Stats))
	}
}

func TestStatGroupsKeyAlwaysRequired(t *testing.T) {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	item := &parser.Item{Advanced: true, Class: "Wands", Rarity: parser.RarityRare, BaseType: "Wand", Mods: []parser.Mod{
		tiered(E, P, "", 1, "+120 to maximum Life"),
		tiered(E, S, "", 1, "30% increased Movement Speed"),
		tiered(E, S, "", 3, "+1 to Level of all Projectile Skills"),
		tiered(E, P, "", 4, "+5 to Strength"),
	}}
	m := fakeMatcher{
		"explicit|+1 to Level of all Projectile Skills": mt("explicit", "stat_1202301673", 1),
		"explicit|+120 to maximum Life":                 mt("explicit", "stat_3299347043", 120),
	}
	for k, v := range testMatcher {
		m[k] = v
	}
	for name, opt := range map[string]statOptions{"strict": strictStats, "relaxed": relaxedStats} {
		groups, _, sum := statGroups(item, m, opt, false)
		f := filterByID(groups, "explicit.stat_1202301673")
		ids := groupIDs(groups)
		if f == nil || f.Value == nil || *f.Value.Min != 1 || !contains(ids["and"], "explicit.stat_1202301673") {
			t.Errorf("%s: key mod not required with the strict bound: %v %+v", name, ids, f)
		}
		if !contains(sum.Required, "explicit.stat_1202301673") {
			t.Errorf("%s: summary required = %v", name, sum.Required)
		}
		// The key mod does not use up the cap of the other required mods.
		if name == "relaxed" && (len(ids["and"]) != 3 || !contains(ids["and"], "pseudo.pseudo_total_life") || !contains(ids["and"], "pseudo.pseudo_increased_movement_speed")) {
			// relaxed cap is 2 non-key mods: the life and movement speed totals
			t.Errorf("relaxed and = %v", ids["and"])
		}
	}
	// A key roll of 3 keeps its strict factor in the relaxed retry (0.9 × 3 = 2.7 → 3).
	item.Mods[2].Text = "+3 to Level of all Projectile Skills"
	m["explicit|+3 to Level of all Projectile Skills"] = mt("explicit", "stat_1202301673", 3)
	groups, _, _ := statGroups(item, m, relaxedStats, false)
	if f := filterByID(groups, "explicit.stat_1202301673"); f == nil || *f.Value.Min != 3 {
		t.Errorf("relaxed key bound = %+v", f)
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func TestStatGroupsTrashSkipped(t *testing.T) {
	E, P := parser.ModExplicit, parser.AffixPrefix
	item := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, BaseType: "Archon Crown", Mods: []parser.Mod{
		tiered(E, P, "", 1, "20% increased Light Radius"),
		tiered(E, P, "", 1, "+120 to maximum Life"),
		tiered(E, P, "", 3, "+5 to Strength"),
	}}
	m := fakeMatcher{
		"explicit|20% increased Light Radius": mt("explicit", "stat_1263695895", 20),
		"explicit|+120 to maximum Life":       mt("explicit", "stat_3299347043", 120),
	}
	for k, v := range testMatcher {
		m[k] = v
	}
	groups, unmatched, sum := statGroups(item, m, strictStats, false)
	if filterByID(groups, "explicit.stat_1263695895") != nil {
		t.Errorf("trash mod searched: %v", groupIDs(groups))
	}
	if len(sum.Skipped) != 1 || sum.Skipped[0] != "20% increased Light Radius" || len(sum.Trash) != 1 || len(unmatched) != 0 {
		t.Errorf("skipped %v trash %v unmatched %v", sum.Skipped, sum.Trash, unmatched)
	}
	// The count group is over the valuable mods only: life and strength → plain "and".
	if ids := groupIDs(groups); len(ids["and"])+len(ids["count"]) != 2 {
		t.Errorf("groups = %v", ids)
	}
	// A config "normal" entry brings it back.
	rules, _ := modvalue.New(nil, nil, []string{"#% increased Light Radius"}, 0)
	opt := strictStats
	opt.rules = rules
	groups, _, _ = statGroups(item, m, opt, false)
	if filterByID(groups, "explicit.stat_1263695895") == nil {
		t.Errorf("normal override still skipped: %v", groupIDs(groups))
	}
}

func TestKeyUnmatchedWarns(t *testing.T) {
	item := &parser.Item{Advanced: true, Class: "Wands", Rarity: parser.RarityRare, BaseType: "Wand", Mods: []parser.Mod{
		tiered(parser.ModExplicit, parser.AffixPrefix, "", 1, "+1 to Level of all Projectile Skills"),
		tiered(parser.ModExplicit, parser.AffixPrefix, "", 1, "+120 to maximum Life"),
	}}
	p := BuildQuery(item, fakeMatcher{"explicit|+120 to maximum Life": mt("explicit", "stat_3299347043", 120)}, fakeGame{})
	want := `could not require "+1 to Level of all Projectile Skills" in the search`
	if len(p.Warnings) != 1 || p.Warnings[0] != want {
		t.Errorf("warnings = %q, want %q", p.Warnings, want)
	}
	if len(p.Unmatched) != 1 {
		t.Errorf("unmatched = %v", p.Unmatched)
	}
	// Without a matcher at all the same warning.
	if p := BuildQuery(item, nil, fakeGame{}); len(p.Warnings) != 1 {
		t.Errorf("no matcher warnings = %q", p.Warnings)
	}
}

// explicitMatcher is a fakeMatcher whose index also lists explicit twins of
// the stats in twins (stat numbers), like the real stat list.
type explicitMatcher struct {
	fakeMatcher
	twins map[string]bool
}

func (m explicitMatcher) ExplicitID(id string) (string, bool) {
	_, rest, _ := strings.Cut(id, ".")
	e := "explicit." + rest
	return e, m.twins[e]
}

func pseudoItem(class string, mods ...parser.Mod) *parser.Item {
	return &parser.Item{Advanced: true, Class: class, Rarity: parser.RarityRare, BaseType: "Base", Mods: mods}
}

func TestPseudoReplacesSourceSpecificStats(t *testing.T) {
	E, P := parser.ModExplicit, parser.AffixPrefix
	item := pseudoItem("Rings",
		tiered(parser.ModDesecrated, P, "", 1, "+12 to Strength and Dexterity"),
		tiered(parser.ModImplicit, parser.AffixImplicit, "", 0, "+15 to Strength"),
		tiered(E, P, "", 1, "+120 to maximum Life"))
	m := explicitMatcher{fakeMatcher: fakeMatcher{
		"desecrated|+12 to Strength and Dexterity": mt("desecrated", "stat_3261801346", 12),
		"explicit|+120 to maximum Life":            mt("explicit", "stat_3299347043", 120),
	}}
	for _, c := range []struct {
		opt           statOptions
		str, dex, lif float64
	}{{strictStats, 24, 11, 157}, {relaxedStats, 22, 10, 139}} { // × 0.9 and × 0.8
		groups, unmatched, _ := statGroups(item, m, c.opt, false)
		for _, g := range groups {
			for _, f := range g.Filters {
				if strings.HasPrefix(f.ID, "desecrated.") {
					t.Errorf("source-specific filter %s", f.ID)
				}
			}
		}
		if f := filterByID(groups, "pseudo.pseudo_total_strength"); f == nil || *f.Value.Min != c.str { // 27 × 0.9 = 24.3
			t.Errorf("strength = %+v", f)
		}
		if f := filterByID(groups, "pseudo.pseudo_total_dexterity"); f == nil || *f.Value.Min != c.dex { // 12 × 0.9 = 10.8
			t.Errorf("dexterity = %+v", f)
		}
		// Life counts Strength twice: 120 + 2 × 27 = 174.
		if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != c.lif { // 174 × 0.9 = 156.6
			t.Errorf("life = %+v", f)
		}
		if len(unmatched) != 0 {
			t.Errorf("unmatched = %v", unmatched)
		}
	}
	// Strength from an implicit alone creates no filter.
	groups, _, _ := statGroups(pseudoItem("Rings", tiered(parser.ModImplicit, parser.AffixImplicit, "", 0, "+15 to Strength"),
		tiered(E, P, "", 1, "+120 to maximum Life")), m, strictStats, false)
	if filterByID(groups, "pseudo.pseudo_total_strength") != nil {
		t.Errorf("implicit-only strength searched: %v", groupIDs(groups))
	}
}

func TestOtherSourcesSearchedByExplicitID(t *testing.T) {
	P := parser.AffixPrefix
	item := pseudoItem("Gloves",
		tiered(parser.ModDesecrated, P, "", 1, "20% increased Physical Damage"),
		tiered(parser.ModCrafted, P, "", 1, "+7 to Spirit"),
		tiered(parser.ModDesecrated, P, "", 1, "+3 to Accuracy Rating"))
	m := explicitMatcher{
		fakeMatcher: fakeMatcher{
			"desecrated|20% increased Physical Damage": mt("desecrated", "stat_1509134228", 20),
			"crafted|+7 to Spirit":                     mt("crafted", "stat_3981240776", 7),
			"desecrated|+3 to Accuracy Rating":         mt("desecrated", "stat_999", 3),
		},
		twins: map[string]bool{"explicit.stat_1509134228": true, "explicit.stat_3981240776": true},
	}
	groups, _, _ := statGroups(item, m, strictStats, false)
	for _, id := range []string{"explicit.stat_1509134228", "explicit.stat_3981240776"} {
		if filterByID(groups, id) == nil {
			t.Errorf("%s missing: %v", id, groupIDs(groups))
		}
	}
	// No explicit twin: the stat keeps its own category's id.
	if filterByID(groups, "desecrated.stat_999") == nil {
		t.Errorf("no-twin stat dropped: %v", groupIDs(groups))
	}
	// A plain matcher (no stat list to ask) keeps the matched ids.
	groups, _, _ = statGroups(item, m.fakeMatcher, strictStats, false)
	if filterByID(groups, "desecrated.stat_1509134228") == nil {
		t.Errorf("plain matcher: %v", groupIDs(groups))
	}
	// The same stat as explicit and desecrated is one filter whose value sums.
	both := pseudoItem("Gloves", tiered(parser.ModDesecrated, P, "", 1, "20% increased Physical Damage"),
		tiered(parser.ModExplicit, P, "", 1, "10% increased Physical Damage"))
	m.fakeMatcher["explicit|10% increased Physical Damage"] = mt("explicit", "stat_1509134228", 10)
	groups, _, _ = statGroups(both, m, strictStats, false)
	if f := filterByID(groups, "explicit.stat_1509134228"); f == nil || *f.Value.Min != 27 || len(groupIDs(groups)["and"])+len(groupIDs(groups)["count"]) != 1 {
		t.Errorf("merged = %+v %v", f, groupIDs(groups))
	}
}

func TestFracturedLifeIsPseudoInAndGroup(t *testing.T) {
	item := pseudoItem("Rings",
		tiered(parser.ModFractured, parser.AffixPrefix, "", 4, "+120 to maximum Life"),
		tiered(parser.ModExplicit, parser.AffixPrefix, "", 3, "+5 to Strength"),
		tiered(parser.ModExplicit, parser.AffixSuffix, "", 3, "+59 to Accuracy Rating"),
		tiered(parser.ModExplicit, parser.AffixSuffix, "", 3, "+1 to Level of all Minion Skills"),
		tiered(parser.ModExplicit, parser.AffixSuffix, "", 3, "+46 to Spirit"),
		tiered(parser.ModExplicit, parser.AffixSuffix, "", 3, "+30 to Intelligence"))
	groups, _, sum := statGroups(item, testMatcher, relaxedStats, false)
	if !contains(groupIDs(groups)["and"], "pseudo.pseudo_total_life") || !contains(sum.Required, "pseudo.pseudo_total_life") {
		t.Errorf("groups = %v", groupIDs(groups))
	}
	if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != 104 { // (120 + 2 × 5) × 0.8 relaxed
		t.Errorf("life = %+v", f)
	}
}

func TestMovementSpeedKeyPseudo(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	item := &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityRare, BaseType: "Sandsworn Sandals", Mods: []parser.Mod{
		tiered(parser.ModEnchant, parser.AffixNone, "", 0, "10% increased Movement Speed"),
		tiered(E, S, "", 5, "30% increased Movement Speed"),
		tiered(E, S, "", 1, "+120 to maximum Life"),
		tiered(E, S, "", 1, "+82 to Armour"),
		tiered(E, S, "", 1, "+5 to Strength"),
	}}
	for name, opt := range map[string]statOptions{"strict": strictStats, "relaxed": relaxedStats} {
		groups, _, _ := statGroups(item, testMatcher, opt, false)
		f := filterByID(groups, "pseudo.pseudo_increased_movement_speed")
		if f == nil || !contains(groupIDs(groups)["and"], "pseudo.pseudo_increased_movement_speed") || *f.Value.Min != 36 { // (10+30) × 0.9
			t.Errorf("%s: movement speed = %+v in %v", name, f, groupIDs(groups))
		}
		if filterByID(groups, "explicit.stat_2250533757") != nil || filterByID(groups, "enchant.stat_2250533757") != nil {
			t.Errorf("%s: part stat still searched: %v", name, groupIDs(groups))
		}
	}
	// Tier 5 alone would be weak filler, but a key mod is always kept.
	groups, _, sum := statGroups(pseudoItem("Boots", tiered(E, S, "", 7, "30% increased Movement Speed")), testMatcher, strictStats, false)
	if filterByID(groups, "pseudo.pseudo_increased_movement_speed") == nil || len(sum.Skipped) != 0 {
		t.Errorf("weak key pseudo: %v skipped %v", groupIDs(groups), sum.Skipped)
	}
	// Off boots it is an ordinary (here weak, skipped) mod.
	groups, _, sum = statGroups(pseudoItem("Gloves", tiered(E, S, "", 7, "30% increased Movement Speed")), testMatcher, strictStats, false)
	if filterByID(groups, "pseudo.pseudo_increased_movement_speed") != nil || len(sum.Skipped) != 1 {
		t.Errorf("gloves: %v skipped %v", groupIDs(groups), sum.Skipped)
	}
}

func TestLifeTotalIncludesStrengthAndTrashNeverFeeds(t *testing.T) {
	E, P := parser.ModExplicit, parser.AffixPrefix
	item := pseudoItem("Rings",
		tiered(E, P, "", 1, "+30 to maximum Life"),
		tiered(parser.ModImplicit, parser.AffixImplicit, "", 0, "+20 to Strength"),
		tiered(parser.ModRune, parser.AffixNone, "", 0, "+10 to Strength"))
	m := fakeMatcher{"explicit|+30 to maximum Life": mt("explicit", "stat_3299347043", 30)}
	groups, _, _ := statGroups(item, m, strictStats, false)
	if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != 81 { // (30 + 2 × 30) × 0.9
		t.Errorf("life = %+v", f)
	}
	// Strength configured as trash feeds nothing, in the total either.
	rules, _ := modvalue.New(nil, []string{"# to Strength"}, nil, 0)
	opt := strictStats
	opt.rules = rules
	item.Mods = append(item.Mods, tiered(E, P, "", 1, "+25 to Strength"))
	groups, _, sum := statGroups(item, m, opt, false)
	if filterByID(groups, "pseudo.pseudo_total_strength") != nil || len(sum.Trash) != 1 {
		t.Errorf("trash strength: %v trash %v", groupIDs(groups), sum.Trash)
	}
	if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != 27 { // 30 × 0.9: no Strength counted
		t.Errorf("life with trash strength = %+v", f)
	}
}

func TestEnergyShieldPseudosSkippedOnArmour(t *testing.T) {
	E, P := parser.ModExplicit, parser.AffixPrefix
	mods := []parser.Mod{tiered(E, P, "", 1, "+90 to maximum Energy Shield"), tiered(E, P, "", 1, "123% increased Energy Shield")}
	groups, _, _ := statGroups(pseudoItem("Helmets", mods...), testMatcher, strictStats, false)
	for _, id := range groupIDs(groups)["and"] {
		if strings.HasPrefix(id, "pseudo.") {
			t.Errorf("armour got %s", id)
		}
	}
	// Jewellery: a global total.
	groups, _, _ = statGroups(pseudoItem("Amulets", tiered(E, P, "", 1, "+90 to maximum Energy Shield")), testMatcher, strictStats, false)
	if f := filterByID(groups, "pseudo.pseudo_total_energy_shield"); f == nil || *f.Value.Min != 81 {
		t.Errorf("amulet ES = %+v", f)
	}
}

func uniqueBoots(mods ...parser.Mod) *parser.Item {
	return &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityUnique, Name: "Wanderlust", BaseType: "Wool Shoes", Mods: mods}
}

func TestUniqueSearchRequiresKeyMods(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	item := uniqueBoots(tiered(E, S, "", 0, "25% increased Movement Speed"), tiered(E, S, "", 0, "+30 to maximum Life"))
	p := BuildQuery(item, testMatcher, fakeGame{})
	if p.Search.Query.Name != "Wanderlust" {
		t.Errorf("name = %q", p.Search.Query.Name)
	}
	ids := groupIDs(p.Search.Query.Stats)
	if len(p.Search.Query.Stats) != 1 || len(ids["and"]) != 1 || ids["and"][0] != "pseudo.pseudo_increased_movement_speed" {
		t.Fatalf("stats = %v, want only the key movement speed pseudo", ids)
	}
	if f := filterByID(p.Search.Query.Stats, "pseudo.pseudo_increased_movement_speed"); *f.Value.Min != 23 { // 25 × 0.9 = 22.5
		t.Errorf("bound = %v", *f.Value.Min)
	}
	if p.Relaxed != nil {
		t.Error("unique plans have no relaxed retry")
	}
	// A unique without key mods keeps its plain name search.
	plain := BuildQuery(uniqueBoots(tiered(E, S, "", 0, "+30 to maximum Life")), testMatcher, fakeGame{})
	if len(plain.Search.Query.Stats) != 0 {
		t.Errorf("plain unique stats = %v", groupIDs(plain.Search.Query.Stats))
	}
	// A key mod that no stat covers warns.
	gem := uniqueBoots(tiered(E, S, "", 0, "+1 to Level of all Projectile Skills"))
	if p := BuildQuery(gem, fakeMatcher{}, fakeGame{}); len(p.Warnings) != 1 || len(p.Search.Query.Stats) != 0 {
		t.Errorf("warnings = %q, stats %v", p.Warnings, p.Search.Query.Stats)
	}
}
