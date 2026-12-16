package trade

import (
	"encoding/json"
	"reflect"
	"slices"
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
	), testMatcher, strictStats, localTotals{})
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
	), testMatcher, strictStats, localTotals{})
	if filterByID(groups, PseudoEleRes) != nil || len(sum.Skipped) != 2 {
		t.Errorf("weak resistances: groups %v skipped %v", groupIDs(groups), sum.Skipped)
	}

	// A total that is not positive gives no filter.
	groups, _, _ = statGroups(ring(
		tiered(E, S, "", 2, "+9% to Fire Resistance"),
		mod(parser.ModImplicit, "-30% to Cold Resistance"),
	), testMatcher, strictStats, localTotals{})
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
	), neg, strictStats, localTotals{})
	if ids := groupIDs(groups); filterByID(groups, "explicit.stat_3372524247") != nil || filterByID(groups, PseudoEleRes) != nil || len(unmatched) != 0 {
		t.Errorf("lone negative resistance: %v, unmatched %v", ids, unmatched)
	}
	// With a positive part it lowers the total.
	groups, _, _ = statGroups(ring(
		tiered(E, S, "", 3, "-10% to Fire Resistance"),
		tiered(E, S, "", 2, "+40% to Cold Resistance"),
	), neg, strictStats, localTotals{})
	if f := filterByID(groups, PseudoEleRes); f == nil || *f.Value.Min != 27 || filterByID(groups, "explicit.stat_3372524247") != nil { // 30 × 0.9
		t.Errorf("negative part: %v, total %+v", groupIDs(groups), f)
	}

	// Implicit / rune resistances alone are fixed by the base or swappable.
	groups, _, _ = statGroups(ring(
		mod(parser.ModImplicit, "+28% to Cold Resistance"),
		tiered(E, S, "", 2, "+5 to Strength"),
	), testMatcher, strictStats, localTotals{})
	if filterByID(groups, PseudoEleRes) != nil {
		t.Errorf("implicit-only resistance searched: %v", groupIDs(groups))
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
	// At 20 % quality: the defences as shown (TestDefenceQualityNorm has the rest).
	helmet := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, BaseType: "Archon Crown", ItemLevel: 82, Quality: 20,
		Properties: map[string]float64{"Energy Shield": 349, "Armour": 70},
		Mods: []parser.Mod{
			tiered(E, P, "", 1, "110% increased Energy Shield"),
			tiered(E, P, "", 2, "+40 to maximum Energy Shield"),
			tiered(parser.ModFractured, P, "", 3, "+60 to Armour"),
			tiered(E, P, "", 3, "25% increased Armour and Energy Shield"),
			tiered(E, S, "", 2, "+30 to Intelligence"),
		}}
	p := BuildQuery(helmet, m, fakeGame{})
	if ids := groupIDs(p.Search.Query.Stats); len(ids["and"]) != 1 || ids["and"][0] != "explicit.stat_328541901" || len(ids["count"]) != 0 {
		t.Errorf("helmet stats = %v", ids)
	}
	if len(p.Mods.Defence) != 4 || len(p.Unmatched) != 0 {
		t.Errorf("helmet summary = %+v, unmatched %v", p.Mods, p.Unmatched)
	}
	eq := p.Search.Query.Filters[GroupEquipment]
	if eq == nil || *eq.Filters["es"].Min != 314 || *eq.Filters["ar"].Min != 63 || len(eq.Filters) != 2 { // 349 × 0.9, 70 × 0.9
		t.Fatalf("helmet defence filters = %+v", eq)
	}
	// The loose search asks for 80 % of the totals.
	loose := p.Ladder.Loose()
	if r := loose.Search.Query.Filters[GroupEquipment]; loose.Kind != FallbackLoose || *r.Filters["es"].Min != 279 || *r.Filters["ar"].Min != 56 {
		t.Errorf("loose (%s) defence filters = %+v", loose.Kind, r)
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
	// searched by its item level band and has a fallback ladder.
	defOnly := &parser.Item{Advanced: true, Class: "Helmets", Rarity: parser.RarityRare, BaseType: "Archon Crown", ItemLevel: 84,
		Properties: map[string]float64{"Energy Shield": 349},
		Mods:       []parser.Mod{tiered(E, P, "", 1, "110% increased Energy Shield"), tiered(E, P, "", 2, "+40 to maximum Energy Shield")}}
	p = BuildQuery(defOnly, m, fakeGame{})
	if ilvl := p.Search.Query.Filters[GroupType].Filters["ilvl"]; len(p.Search.Query.Stats) != 0 || *ilvl.Min != 82 || p.Ladder == nil {
		t.Errorf("defence only: stats %v, ilvl %v, ladder %+v", groupIDs(p.Search.Query.Stats), *ilvl.Min, p.Ladder)
	}

	// A normal base's defences come from its type and quality, which the
	// search already pins: no defence filters.
	base := &parser.Item{Class: "Helmets", Rarity: parser.RarityNormal, BaseType: "Archon Crown", ItemLevel: 82,
		Properties: map[string]float64{"Energy Shield": 120}}
	if p = BuildQuery(base, m, fakeGame{}); p.Search.Query.Filters[GroupEquipment] != nil {
		t.Errorf("normal base: equipment filters %+v", p.Search.Query.Filters[GroupEquipment])
	}

	// Maximum Energy Shield on a ring is a global stat, not a defence total:
	// its own stat in the exact search, the global total in the ladder's
	// searches (the totals selection).
	ring := &parser.Item{Class: "Rings", Rarity: parser.RarityRare, BaseType: "Sapphire Ring", ItemLevel: 82,
		Properties: map[string]float64{"Energy Shield": 31},
		Mods:       []parser.Mod{tiered(E, P, "", 2, "+31 to maximum Energy Shield")}}
	p = BuildQuery(ring, m, fakeGame{})
	if p.Search.Query.Filters[GroupEquipment] != nil || filterByID(p.Search.Query.Stats, "explicit.stat_3489782002") == nil {
		t.Errorf("ring: filters %+v, stats %v", p.Search.Query.Filters, groupIDs(p.Search.Query.Stats))
	}
	if near := p.Ladder.Near(); near == nil || filterByID(near.Search.Query.Stats, "pseudo.pseudo_total_energy_shield") == nil {
		t.Errorf("ring: near %+v", near)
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
	groups, _, sum := statGroups(item, m, strictStats, localTotals{})
	f := filterByID(groups, "explicit.stat_1202301673")
	ids := groupIDs(groups)
	if f == nil || f.Value == nil || *f.Value.Min != 1 || len(ids["and"]) == 0 || ids["and"][0] != "explicit.stat_1202301673" {
		t.Errorf("key mod not required first with the strict bound: %v %+v", ids, f)
	}
	if !contains(sum.Required, "explicit.stat_1202301673") {
		t.Errorf("summary required = %v", sum.Required)
	}
	// A key roll of 3 keeps its strict factor at 80 % (the loose rung):
	// 0.9 × 3 = 2.7 → 3, not 0.8 × 3 = 2.4 → 2.
	item.Mods[2].Text = "+3 to Level of all Projectile Skills"
	m["explicit|+3 to Level of all Projectile Skills"] = mt("explicit", "stat_1202301673", 3)
	if f := filterByID(groupsAt(item, m, strictStats, RelaxedStatMinFactor), "explicit.stat_1202301673"); f == nil || *f.Value.Min != 3 {
		t.Errorf("key bound at 80 %% = %+v", f)
	}
}

// groupsAt is the stat groups of item's selection with every non-key value
// at factor (what the loose rung does).
func groupsAt(item *parser.Item, m stats.Matcher, opt statOptions, factor float64) []StatGroup {
	sel, _, _ := selectStats(item, m, opt, localTotals{})
	return statGroupsOf(sel.keys, sel.and, factor)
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
	groups, unmatched, sum := statGroups(item, m, strictStats, localTotals{})
	if filterByID(groups, "explicit.stat_1263695895") != nil {
		t.Errorf("trash mod searched: %v", groupIDs(groups))
	}
	if len(sum.Skipped) != 1 || sum.Skipped[0] != "20% increased Light Radius" || len(sum.Trash) != 1 || len(unmatched) != 0 {
		t.Errorf("skipped %v trash %v unmatched %v", sum.Skipped, sum.Trash, unmatched)
	}
	// Only the two searched mods are filters, both required: life and strength.
	if ids := groupIDs(groups); len(ids["and"]) != 2 || len(ids["count"]) != 0 {
		t.Errorf("groups = %v", ids)
	}
	// A config "normal" entry brings it back.
	rules, _ := modvalue.New(nil, nil, []string{"#% increased Light Radius"}, 0)
	opt := strictStats
	opt.rules = rules
	groups, _, _ = statGroups(item, m, opt, localTotals{})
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
		factor        float64
		str, dex, lif float64
	}{{StatMinFactor, 24, 11, 157}, {RelaxedStatMinFactor, 22, 10, 139}} { // × 0.9 and × 0.8 (the loose rung)
		groups := groupsAt(item, m, strictStats, c.factor)
		_, unmatched, _ := statGroups(item, m, strictStats, localTotals{})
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
		tiered(E, P, "", 1, "+120 to maximum Life")), m, strictStats, localTotals{})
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
	groups, _, _ := statGroups(item, m, strictStats, localTotals{})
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
	groups, _, _ = statGroups(item, m.fakeMatcher, strictStats, localTotals{})
	if filterByID(groups, "desecrated.stat_1509134228") == nil {
		t.Errorf("plain matcher: %v", groupIDs(groups))
	}
	// The same stat as explicit and desecrated is one filter whose value sums.
	both := pseudoItem("Gloves", tiered(parser.ModDesecrated, P, "", 1, "20% increased Physical Damage"),
		tiered(parser.ModExplicit, P, "", 1, "10% increased Physical Damage"))
	m.fakeMatcher["explicit|10% increased Physical Damage"] = mt("explicit", "stat_1509134228", 10)
	groups, _, _ = statGroups(both, m, strictStats, localTotals{})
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
	_, _, sum := statGroups(item, testMatcher, strictStats, localTotals{})
	groups := groupsAt(item, testMatcher, strictStats, RelaxedStatMinFactor)
	if !contains(groupIDs(groups)["and"], "pseudo.pseudo_total_life") || !contains(sum.Required, "pseudo.pseudo_total_life") {
		t.Errorf("groups = %v", groupIDs(groups))
	}
	if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != 104 { // (120 + 2 × 5) × 0.8 (the loose rung)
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
	for name, factor := range map[string]float64{"strict": StatMinFactor, "loose": RelaxedStatMinFactor} {
		groups := groupsAt(item, testMatcher, strictStats, factor)
		f := filterByID(groups, "pseudo.pseudo_increased_movement_speed")
		if f == nil || !contains(groupIDs(groups)["and"], "pseudo.pseudo_increased_movement_speed") || *f.Value.Min != 36 { // (10+30) × 0.9
			t.Errorf("%s: movement speed = %+v in %v", name, f, groupIDs(groups))
		}
		if filterByID(groups, "explicit.stat_2250533757") != nil || filterByID(groups, "enchant.stat_2250533757") != nil {
			t.Errorf("%s: part stat still searched: %v", name, groupIDs(groups))
		}
	}
	// Tier 5 alone would be weak filler, but a key mod is always kept.
	groups, _, sum := statGroups(pseudoItem("Boots", tiered(E, S, "", 7, "30% increased Movement Speed")), testMatcher, strictStats, localTotals{})
	if filterByID(groups, "pseudo.pseudo_increased_movement_speed") == nil || len(sum.Skipped) != 0 {
		t.Errorf("weak key pseudo: %v skipped %v", groupIDs(groups), sum.Skipped)
	}
	// Off boots it is an ordinary (here weak, skipped) mod.
	groups, _, sum = statGroups(pseudoItem("Gloves", tiered(E, S, "", 7, "30% increased Movement Speed")), testMatcher, strictStats, localTotals{})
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
	groups, _, _ := statGroups(item, m, strictStats, localTotals{})
	if f := filterByID(groups, "pseudo.pseudo_total_life"); f == nil || *f.Value.Min != 81 { // (30 + 2 × 30) × 0.9
		t.Errorf("life = %+v", f)
	}
	// Strength configured as trash feeds nothing, in the total either (the
	// user's trash pattern beats the built-in minor one).
	rules, _ := modvalue.New(nil, []string{"# to Strength"}, nil, 0)
	opt := strictStats
	opt.rules = rules
	item.Mods = append(item.Mods, tiered(E, P, "", 1, "+25 to Strength"))
	groups, _, sum := statGroups(item, m, opt, localTotals{})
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
	groups, _, _ := statGroups(pseudoItem("Helmets", mods...), testMatcher, strictStats, localTotals{})
	for _, id := range groupIDs(groups)["and"] {
		if strings.HasPrefix(id, "pseudo.") {
			t.Errorf("armour got %s", id)
		}
	}
	// Jewellery: a global total.
	groups, _, _ = statGroups(pseudoItem("Amulets", tiered(E, P, "", 1, "+90 to maximum Energy Shield")), testMatcher, strictStats, localTotals{})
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
	if p.Ladder != nil {
		t.Error("unique plans have no fallback ladder")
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

// skullWhorl is the ring of the hard-stat fallback bug report: worth 12+
// divine, priced at 33 exalted by the old relaxed retry.
const skullWhorl = `Item Class: Rings
Rarity: Rare
Skull Whorl
Topaz Ring
--------
Requires: Level 60
--------
Item Level: 75
--------
{ Implicit Modifier — Elemental, Lightning, Resistance }
+23(20-30)% to Lightning Resistance
--------
{ Prefix Modifier "Electrocuting" (Tier: 1) — Damage, Elemental, Lightning, Attack }
Adds 3(1-4) to 66(60-71) Lightning damage to Attacks
{ Prefix Modifier "Blue" (Tier: 2) — Mana }
+158(150-164) to maximum Mana
{ Prefix Modifier "Collector's" (Tier: 2) }
14(12-15)% increased Rarity of Items found
{ Suffix Modifier "of the Thunderhead" (Tier: 5) — Elemental, Lightning, Resistance }
+24(21-25)% to Lightning Resistance
{ Suffix Modifier "of the Ice" (Tier: 2) — Elemental, Cold, Resistance }
+36(36-40)% to Cold Resistance
{ Desecrated Suffix Modifier "of Raiding" (Tier: 2) }
13(11-14)% increased Rarity of Items found
`

func parseItem(t *testing.T, text string) *parser.Item {
	t.Helper()
	item, err := parser.Parse(text)
	if err != nil || item == nil {
		t.Fatalf("parse: %v", err)
	}
	return item
}

// wantFilter is one stat filter of a group: its id and min.
type wantFilter struct {
	id  string
	min float64
}

func checkFilters(t *testing.T, name string, g StatGroup, want []wantFilter) {
	t.Helper()
	var got []wantFilter
	for _, f := range g.Filters {
		w := wantFilter{id: f.ID}
		if f.Value != nil && f.Value.Min != nil {
			w.min = *f.Value.Min
		}
		got = append(got, w)
	}
	if len(got) != len(want) {
		t.Errorf("%s: filters = %v, want %v", name, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s: filters = %v, want %v", name, got, want)
			return
		}
	}
}

// The ring's totals selection (every ladder stat at 90 %, Subset of all):
// rarity is valuable (tier 2 → effective 1) and leads; the T1 lightning
// damage follows, then mana and the resistance total (both tier 2) in item
// order.
func TestStatPriorityRing(t *testing.T) {
	p := BuildQuery(parseItem(t, skullWhorl), snapshotIndex(t), snapshotGame(t))
	tot := p.Ladder.Subset([]int{0, 1, 2, 3})
	if tot == nil {
		t.Fatal("no search of every stat")
	}
	totals := tot.Search.Query
	if len(totals.Stats) != 1 || totals.Stats[0].Type != "and" {
		t.Fatalf("stats = %+v", totals.Stats)
	}
	checkFilters(t, "ring", totals.Stats[0], []wantFilter{
		{"explicit.stat_3917489142", 24},   // 27 % rarity × 0.9
		{"explicit.stat_1754445556", 31.1}, // (3 + 66) / 2 × 0.9
		{"pseudo.pseudo_total_mana", 142},  // 158 × 0.9
		{PseudoEleRes, 75},                 // (23 + 24 + 36) × 0.9
	})
}

// The exact search matches the ring stat for stat (spec section 1b): mana
// and each resistance by its own explicit stat, the two rarity lines summed
// into one filter, the implicit resistance not searched. Five filters, all
// required, in priority order.
func TestExactIsStatForStat(t *testing.T) {
	ix := snapshotIndex(t)
	p := BuildQuery(parseItem(t, skullWhorl), ix, snapshotGame(t))
	id := func(text string) string {
		t.Helper()
		m, ok := ix.Match(parser.Mod{Type: parser.ModExplicit, Text: text, ItemClass: "Rings"})
		if !ok || !strings.HasPrefix(m.ID, "explicit.") {
			t.Fatalf("%q: no explicit stat (%+v)", text, m)
		}
		return m.ID
	}
	q := p.Search.Query
	if q.Type != "Topaz Ring" {
		t.Errorf("type = %q", q.Type)
	}
	if len(q.Stats) != 1 || q.Stats[0].Type != "and" {
		t.Fatalf("stats = %+v", q.Stats)
	}
	checkFilters(t, "exact", q.Stats[0], []wantFilter{
		{idRarity, 24},                     // (14 + 13) × 0.9
		{"explicit.stat_1754445556", 31.1}, // (3 + 66) / 2 × 0.9
		{id("+158 to maximum Mana"), 142},
		{id("+36% to Cold Resistance"), StatBound(36)},
		{id("+24% to Lightning Resistance"), StatBound(24)},
	})
	if b, _ := json.Marshal(q); strings.Contains(string(b), "pseudo.") {
		t.Errorf("exact search has a pseudo stat: %s", b)
	}
	// The summary describes the exact search.
	if len(p.Mods.Required) != 5 || p.Mods.Required[2] != id("+158 to maximum Mana") {
		t.Errorf("summary = %+v", p.Mods)
	}
}

// prioMatcher answers the real index's ids for the mods of TestStatPriority.
var prioMatcher = fakeMatcher{
	"explicit|14% increased Rarity of Items found":  mtt("explicit", "stat_3917489142", "#% increased Rarity of Items found", 14),
	"explicit|+30 to Spirit":                        mtt("explicit", "stat_3981240776", "# to Spirit", 30),
	"explicit|+100 to Accuracy Rating":              mtt("explicit", "stat_803737631", "# to Accuracy Rating", 100),
	"explicit|20% increased Mana Regeneration Rate": mtt("explicit", "stat_789117908", "#% increased Mana Regeneration Rate", 20),
	"explicit|30% increased Spell Damage":           mtt("explicit", "stat_2974417149", "#% increased Spell Damage", 30),
	"explicit|15% increased Cast Speed":             mtt("explicit", "stat_2891184298", "#% increased Cast Speed", 15),
	"explicit|20% increased Critical Hit Chance":    mtt("explicit", "stat_587431675", "#% increased Critical Hit Chance", 20),
	"explicit|10% increased Attack Speed":           mtt("explicit", "stat_681332047", "#% increased Attack Speed", 10),
}

const (
	idRarity    = "explicit.stat_3917489142"
	idSpirit    = "explicit.stat_3981240776"
	idAccuracy  = "explicit.stat_803737631"
	idManaRegen = "explicit.stat_789117908"
	idSpell     = "explicit.stat_2974417149"
	idCast      = "explicit.stat_2891184298"
	idCrit      = "explicit.stat_587431675"
	idAttack    = "explicit.stat_681332047"
)

// prioMod is an explicit mod of tier tier (0 = unknown) with the text
// prioMatcher knows for stat id.
func prioMod(id string, tier int) parser.Mod {
	for key, m := range prioMatcher {
		if m.ID == id {
			_, text, _ := strings.Cut(key, "|")
			return tiered(parser.ModExplicit, parser.AffixPrefix, "", tier, text)
		}
	}
	panic("no prioMatcher mod for " + id)
}

func prioRing(mods ...parser.Mod) *parser.Item {
	return &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Topaz Ring", ItemLevel: 82, Mods: mods}
}

// Spec 7.3 (replacing section 1's order): every searched mod is a hard
// filter, in priority order: role (valuable, normal, minor), then tier (best
// first, unknown last), then item order. A valuable mod's tier counts two
// better only for the weak rule: mods of effective tier 6 or worse are not
// searched unless key (fractured ones neither). On a ring, accuracy is minor.
func TestStatPriority(t *testing.T) {
	fracturedCrit := func(tier int) parser.Mod {
		return tiered(parser.ModFractured, parser.AffixSuffix, "", tier, "20% increased Critical Hit Chance")
	}
	m := fakeMatcher{"fractured|20% increased Critical Hit Chance": mtt("fractured", "stat_587431675", "#% increased Critical Hit Chance", 20)}
	for k, v := range prioMatcher {
		m[k] = v
	}
	for _, c := range []struct {
		name    string
		mods    []parser.Mod
		and     []string
		skipped []string
	}{
		{
			name: "valuable first, whatever its tier",
			mods: []parser.Mod{prioMod(idSpell, 2), prioMod(idRarity, 4), prioMod(idCrit, 1)},
			and:  []string{idRarity, idCrit, idSpell},
		},
		{
			name:    "valuable T7 is searched (effective 5), normal T7 skipped",
			mods:    []parser.Mod{prioMod(idSpell, 1), prioMod(idCrit, 7), prioMod(idRarity, 7)},
			and:     []string{idRarity, idSpell},
			skipped: []string{"20% increased Critical Hit Chance"},
		},
		{
			name:    "valuable T8 is still weak (effective 6)",
			mods:    []parser.Mod{prioMod(idSpell, 1), prioMod(idRarity, 8)},
			and:     []string{idSpell},
			skipped: []string{"14% increased Rarity of Items found"},
		},
		{
			name: "valuables by their own tier: no bonus in the order",
			mods: []parser.Mod{prioMod(idSpirit, 3), prioMod(idRarity, 1)},
			and:  []string{idRarity, idSpirit},
		},
		{
			name: "minor last, whatever its tier",
			mods: []parser.Mod{prioMod(idAccuracy, 1), prioMod(idSpell, 5), prioMod(idCast, 3), prioMod(idCrit, 4), prioMod(idSpirit, 5)},
			and:  []string{idSpirit, idCast, idCrit, idSpell, idAccuracy},
		},
		{
			name: "unknown tier: after every known tier of its role",
			mods: []parser.Mod{prioMod(idSpell, 0), prioMod(idCrit, 4), prioMod(idCast, 4), prioMod(idRarity, 0)},
			and:  []string{idRarity, idCrit, idCast, idSpell},
		},
		{
			name: "tier-less copy: role, then item order",
			mods: []parser.Mod{prioMod(idAccuracy, 0), prioMod(idSpell, 0), prioMod(idRarity, 0), prioMod(idAttack, 0)},
			and:  []string{idRarity, idSpell, idAttack, idAccuracy},
		},
		{
			name: "a fractured mod gets no boost",
			mods: []parser.Mod{prioMod(idSpell, 1), fracturedCrit(3)},
			and:  []string{idSpell, "fractured.stat_587431675"},
		},
		{
			name:    "a weak fractured mod is skipped",
			mods:    []parser.Mod{prioMod(idSpell, 1), fracturedCrit(7)},
			and:     []string{idSpell},
			skipped: []string{"20% increased Critical Hit Chance"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			groups, _, sum := statGroups(prioRing(c.mods...), m, strictStats, localTotals{})
			ids := groupIDs(groups)
			if strings.Join(ids["and"], ",") != strings.Join(c.and, ",") || len(ids["count"]) != 0 || len(groups) > 1 {
				t.Errorf("groups = %v; want one \"and\" group %v", ids, c.and)
			}
			if strings.Join(sum.Skipped, "|") != strings.Join(c.skipped, "|") {
				t.Errorf("skipped = %q, want %q", sum.Skipped, c.skipped)
			}
		})
	}
}

// MaxStatFilters caps the filters of one search: the lowest-priority mods
// are left out and reported as skipped.
func TestMaxStatFiltersDropsLowestPriority(t *testing.T) {
	m := fakeMatcher{
		"explicit|30% increased Critical Damage Bonus":         mtt("explicit", "stat_3556824919", "#% increased Critical Damage Bonus", 30),
		"explicit|20% increased Elemental Damage with Attacks": mtt("explicit", "stat_387439868", "#% increased Elemental Damage with Attacks", 20),
		"explicit|40% increased Projectile Speed":              mtt("explicit", "stat_3759663284", "#% increased Projectile Speed", 40),
		"explicit|8% increased Skill Speed":                    mtt("explicit", "stat_970213192", "#% increased Skill Speed", 8),
		"explicit|25% increased Fire Damage":                   mtt("explicit", "stat_3962278098", "#% increased Fire Damage", 25),
	}
	for k, v := range prioMatcher {
		m[k] = v
	}
	E, P := parser.ModExplicit, parser.AffixPrefix
	item := prioRing(
		prioMod(idAttack, 5),   // tier 5, first in item order: kept, the 10th
		prioMod(idAccuracy, 1), // minor: the lowest priority
		prioMod(idSpell, 1), prioMod(idCast, 1), prioMod(idCrit, 1),
		tiered(E, P, "", 5, "30% increased Critical Damage Bonus"), // tier 5, after the attack speed
		tiered(E, P, "", 2, "25% increased Fire Damage"), prioMod(idRarity, 2), prioMod(idSpirit, 2),
		tiered(E, P, "", 2, "20% increased Elemental Damage with Attacks"),
		tiered(E, P, "", 2, "40% increased Projectile Speed"),
		tiered(E, P, "", 2, "8% increased Skill Speed"),
	)
	groups, _, sum := statGroups(item, m, strictStats, localTotals{})
	ids := groupIDs(groups)
	if len(ids["and"]) != MaxStatFilters || len(ids["count"]) != 0 || contains(ids["and"], idAccuracy) || contains(ids["and"], "explicit.stat_3556824919") {
		t.Errorf("filters = %v", ids)
	}
	if want := "30% increased Critical Damage Bonus|+100 to Accuracy Rating"; strings.Join(sum.Skipped, "|") != want {
		t.Errorf("skipped = %q, want %q", sum.Skipped, want)
	}
}

// Stat for stat, a pseudo total still takes the mods that cannot be searched
// by their own stat: a negative resistance (no "at most −9 %" filter of its
// own: it only lowers the total) and a mod no stat matches (as without stat
// data). Everything else is its own stat.
func TestExactPseudoOnlyForUnsearchableParts(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	m := fakeMatcher{
		"explicit|-10% to Fire Resistance": mt("explicit", "stat_3372524247", -10),
		"explicit|+40% to Cold Resistance": mt("explicit", "stat_4220027924", 40),
		"explicit|+30 to maximum Life":     mt("explicit", "stat_3299347043", 30),
	}
	item := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Sapphire Ring", Mods: []parser.Mod{
		tiered(E, S, "", 2, "-10% to Fire Resistance"),
		tiered(E, S, "", 2, "+40% to Cold Resistance"),
		tiered(E, S, "", 2, "+30 to maximum Life"),
		tiered(E, S, "", 2, "+20 to Strength"), // no stat matches
	}}
	groups, unmatched, _ := statGroups(item, m, exactStats, localTotals{})
	got := map[string]float64{}
	for _, g := range groups {
		for _, f := range g.Filters {
			if f.Value == nil || f.Value.Min == nil {
				t.Errorf("%s: value %+v, want a min", f.ID, f.Value)
				continue
			}
			got[f.ID] = *f.Value.Min
		}
	}
	want := map[string]float64{
		"explicit.stat_4220027924":     36, // cold by its own stat
		"explicit.stat_3299347043":     27, // life alone (no Strength twice)
		PseudoEleRes:                   27, // (−10 + 40) × 0.9, fed by the fire part
		"pseudo.pseudo_total_strength": 18,
	}
	if !reflect.DeepEqual(got, want) || len(unmatched) != 0 {
		t.Errorf("filters = %v, want %v; unmatched %v", got, want, unmatched)
	}
}

// Spec 7.3: the order of the non-key stats is role (valuable, normal, minor),
// then tier, then item order; fractured mods get no boost. Real items: the
// 13-divine ring and an Energy Shield chest.
func TestStatOrderRoles(t *testing.T) {
	E, F, P, S := parser.ModExplicit, parser.ModFractured, parser.AffixPrefix, parser.AffixSuffix
	m := fakeMatcher{
		"fractured|+128 to Evasion Rating":                  mtt("fractured", "stat_2144192055", "# to Evasion Rating", 128),
		"explicit|27% increased Rarity of Items found":      mtt("explicit", "stat_3917489142", "#% increased Rarity of Items found", 27),
		"explicit|Adds 1 to 67 Lightning damage to Attacks": mtt("explicit", "stat_1754445556", "Adds # to # Lightning damage to Attacks", 34),
		"explicit|+40% to Cold Resistance":                  mt("explicit", "stat_4220027924", 40),
		"explicit|+41% to Lightning Resistance":             mt("explicit", "stat_1671376347", 41),
		"explicit|58% reduced Duration of Bleeding on You": {ID: "explicit.stat_1692879867", Category: "explicit",
			Text: "#% increased Duration of Bleeding on You", Value: -58, Values: []float64{58}, Negated: true},
		"explicit|+44 to Spirit":           mtt("explicit", "stat_3981240776", "# to Spirit", 44),
		"explicit|+33% to Fire Resistance": mt("explicit", "stat_3372524247", 33),
	}
	type want struct {
		label           string
		valuable, minor bool
	}
	check := func(name string, item *parser.Item, exact []string, ladder []want) {
		t.Helper()
		p := BuildQuery(item, m, fakeGame{})
		if ids := groupIDs(p.Search.Query.Stats); strings.Join(ids["and"], ",") != strings.Join(exact, ",") {
			t.Errorf("%s: exact search %v, want %v", name, ids["and"], exact)
		}
		var got []want
		for _, s := range p.Ladder.Stats() {
			got = append(got, want{s.Label, s.Valuable, s.Minor})
		}
		if !reflect.DeepEqual(got, ladder) {
			t.Errorf("%s: ladder stats\n %+v\nwant\n %+v", name, got, ladder)
		}
	}

	ring := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Prismatic Ring", ItemLevel: 82, FracturedItem: true,
		Mods: []parser.Mod{
			tiered(F, S, "", 4, "+128 to Evasion Rating"),
			tiered(E, S, "", 1, "27% increased Rarity of Items found"),
			tiered(E, P, "", 1, "Adds 1 to 67 Lightning damage to Attacks"),
			tiered(E, S, "", 3, "+40% to Cold Resistance"),
			tiered(E, S, "", 3, "+41% to Lightning Resistance"),
		}}
	check("ring", ring,
		[]string{idRarity, "explicit.stat_1754445556", "explicit.stat_4220027924", "explicit.stat_1671376347", "fractured.stat_2144192055"},
		[]want{
			{"27% increased Rarity of Items found", true, false},
			{"Adds 1 to 67 Lightning damage to Attacks", false, false},
			{"+81% total Elemental Resistance", false, false},
			{"+128 to Evasion Rating", false, true}, // minor on a ring
		})
	if p := BuildQuery(ring, m, fakeGame{}); p.Search.Query.Filters[GroupMisc].Filters["fractured_item"].Option != "true" {
		t.Errorf("ring: fractured_item = %+v", p.Search.Query.Filters[GroupMisc])
	}

	chest := &parser.Item{Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Vile Robe", ItemLevel: 82,
		Mods: []parser.Mod{
			tiered(E, S, "", 1, "58% reduced Duration of Bleeding on You"),
			tiered(E, P, "", 3, "+44 to Spirit"),
			tiered(E, S, "", 3, "+33% to Fire Resistance"),
		}}
	check("chest", chest,
		[]string{idSpirit, "explicit.stat_3372524247", "explicit.stat_1692879867"},
		[]want{
			{"+44 to Spirit", true, false},
			{"+33% total Elemental Resistance", false, false},
			{"58% reduced Duration of Bleeding on You", false, true},
		})
}

// Spec 7.3: a pseudo total is minor only when every one of its parts is.
func TestPseudoMinorOnlyWhenAllPartsAre(t *testing.T) {
	E, S := parser.ModExplicit, parser.AffixSuffix
	m := fakeMatcher{
		"explicit|+31 to Strength":            mtt("explicit", "stat_4080418644", "# to Strength", 31),
		"explicit|+12 to all Attributes":      mtt("explicit", "stat_1379411836", "# to all Attributes", 12),
		"explicit|30% increased Spell Damage": mtt("explicit", "stat_2974417149", "#% increased Spell Damage", 30),
	}
	minorOf := func(item *parser.Item) map[string]bool {
		out := map[string]bool{}
		for _, s := range BuildQuery(item, m, fakeGame{}).Ladder.Stats() {
			out[s.Label] = s.Minor
		}
		return out
	}
	only := prioRing(tiered(E, S, "", 1, "30% increased Spell Damage"), tiered(E, S, "", 2, "+31 to Strength"))
	if got := minorOf(only); !got["+31 total to Strength"] || got["30% increased Spell Damage"] {
		t.Errorf("strength alone: minor %v", got)
	}
	mixed := prioRing(tiered(E, S, "", 1, "30% increased Spell Damage"), tiered(E, S, "", 2, "+31 to Strength"), tiered(E, S, "", 2, "+12 to all Attributes"))
	got := minorOf(mixed)
	if minor, ok := got["+43 total to Strength"]; !ok || minor {
		t.Errorf("strength and all attributes: minor %v", got)
	}
}

// Spec 7.3: weak = effective tier 6 or worse unless key; a fractured mod is
// no longer exempt. A weak minor mod is skipped as well.
func TestWeakFracturedSkipped(t *testing.T) {
	m := fakeMatcher{"fractured|20% increased Critical Hit Chance": mtt("fractured", "stat_587431675", "#% increased Critical Hit Chance", 20)}
	for k, v := range prioMatcher {
		m[k] = v
	}
	item := prioRing(prioMod(idSpell, 1), tiered(parser.ModFractured, parser.AffixSuffix, "", 7, "20% increased Critical Hit Chance"), prioMod(idAccuracy, 6))
	item.FracturedItem = true
	groups, _, sum := statGroups(item, m, strictStats, localTotals{})
	if ids := groupIDs(groups); strings.Join(ids["and"], ",") != idSpell {
		t.Errorf("filters = %v, want only spell damage", ids)
	}
	if want := "20% increased Critical Hit Chance|+100 to Accuracy Rating"; strings.Join(sum.Skipped, "|") != want {
		t.Errorf("skipped = %q, want %q", sum.Skipped, want)
	}
}

// Spec 7.4: a pending league mark is not a stat. The real item (an amulet of
// the tuning set) has "Greater Forgemark" as a line under its last suffix.
const forgemarkAmulet = `Item Class: Amulets
Rarity: Rare
Hypnotic Collar
Solar Amulet
--------
Requires: Level 60
--------
Item Level: 81
--------
{ Implicit Modifier }
+13(10-15) to Spirit
--------
{ Prefix Modifier "Hopeful" (Tier: 3) }
4(3-4)% increased maximum Life
{ Desecrated Prefix Modifier "Baronness'" (Tier: 4) }
+36(34-37) to Spirit
{ Fractured Suffix Modifier "of the Yeti" (Tier: 5) }
+24(21-25)% to Cold Resistance
{ Fractured Suffix Modifier "of Immortality" (Tier: 1) }
32.6(29.1-33) Life Regeneration per second
{ Suffix Modifier "of the Sorcerer" (Tier: 1) }
+3 to Level of all Spell Skills
Greater Forgemark
--------
Fractured Item
`

func TestForgemarkPlaceholderSkipped(t *testing.T) {
	item := parseItem(t, forgemarkAmulet)
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	if !slices.Contains(p.Mods.Skipped, "Greater Forgemark") {
		t.Errorf("skipped = %q, want Greater Forgemark in it", p.Mods.Skipped)
	}
	searches := []*SearchRequest{p.Search}
	for _, s := range ladderSearches(p.Ladder) {
		searches = append(searches, s.Search)
	}
	if len(searches) < 3 {
		t.Fatalf("only %d searches", len(searches))
	}
	for i, req := range searches {
		for _, g := range req.Query.Stats {
			for _, f := range g.Filters {
				if strings.Contains(f.ID, "forgemark") {
					t.Errorf("search %d requires %s", i, f.ID)
				}
			}
		}
	}
	for _, s := range p.Ladder.Stats() {
		if strings.Contains(s.Label, "Forgemark") {
			t.Errorf("ladder stat %q", s.Label)
		}
	}
	for _, text := range []string{"Forgemark", "Greater Forgemark", "Perfect Forgemark", "Upgrading Forgemark"} {
		if !isPlaceholder(text) {
			t.Errorf("%q is not a placeholder", text)
		}
	}
	if isPlaceholder("Forgemarks have 10% increased effect") {
		t.Error("a real mod is a placeholder")
	}
}

// The exported text checks the price package's value profiles use: the
// same rules as the search, on a mod's own text.
func TestModTextChecks(t *testing.T) {
	for _, c := range []struct {
		text                       string
		placeholder, def, localDmg bool
	}{
		{"Greater Forgemark", true, false, false},
		{"Forgemark", true, false, false},
		{"+83 to maximum Energy Shield", false, true, false},
		{"109% increased Energy Shield", false, true, false},
		{"36% increased Armour, Evasion and Energy Shield", false, true, false},
		{"+150 to Armour", false, true, false},
		{"+128 to Evasion Rating", false, true, false},
		{"+30 to maximum Life", false, false, false},
		{"Adds 10 to 20 Fire Damage", false, false, true},
		{"Adds 3 to 66 Lightning damage to Attacks", false, false, false},
		{"20% increased Physical Damage", false, false, true},
		{"10% increased Attack Speed", false, false, true},
		{"30% increased Spell Damage", false, false, false},
		// The one locality test, so the "reduced" forms too, which the matcher reads as the same
		// local stat with the value negated.
		{"10% reduced Energy Shield", false, true, false},
		{"12% reduced Evasion and Energy Shield (Local)", false, true, false},
		{"15% reduced Attack Speed", false, false, true},
		{"20% reduced Physical Damage", false, false, true},
		{"35% reduced Attribute Requirements", false, false, false},
		{"Companions have 18% increased Attack Speed", false, false, false},
	} {
		if got := IsPlaceholder(c.text); got != c.placeholder {
			t.Errorf("IsPlaceholder(%q) = %v", c.text, got)
		}
		if got := IsLocalDefenceText(c.text); got != c.def {
			t.Errorf("IsLocalDefenceText(%q) = %v", c.text, got)
		}
		if got := IsLocalDamageText(c.text); got != c.localDmg {
			t.Errorf("IsLocalDamageText(%q) = %v", c.text, got)
		}
	}
}
