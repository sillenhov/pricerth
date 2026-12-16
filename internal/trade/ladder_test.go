package trade

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// ---- the fallback ladder (spec 2026-12-15-hard-stat-fallback-design.md §2) ----

// fallbackNames are short names for the stat ids of the ladder tests.
var fallbackNames = map[string]string{
	idRarity:                                 "rar",
	idSpirit:                                 "spirit",
	idAccuracy:                               "acc",
	idManaRegen:                              "mregen",
	idSpell:                                  "spell",
	idCast:                                   "cast",
	idCrit:                                   "crit",
	idAttack:                                 "attack",
	"explicit.stat_1202301673":               "proj",
	"explicit.stat_1754445556":               "light",
	"pseudo.pseudo_total_mana":               "mana",
	"pseudo.pseudo_total_life":               "life",
	"pseudo.pseudo_increased_movement_speed": "ms",
	PseudoEleRes:                             "res",
	"explicit.stat_3759663284":               "speed",
	"explicit.stat_4220027924":               "cold",
	"explicit.stat_3372524247":               "fire",
}

// describeQuery renders q's stat groups and defence totals compactly:
// "and[acc:90 spell:27] es:314".
func describeQuery(q Query) string {
	var parts []string
	for _, g := range q.Stats {
		var fs []string
		for _, f := range g.Filters {
			n := fallbackNames[f.ID]
			if n == "" {
				n = f.ID
			}
			if f.Value != nil && f.Value.Min != nil {
				n += ":" + strconv.FormatFloat(*f.Value.Min, 'f', -1, 64)
			}
			fs = append(fs, n)
		}
		head := g.Type
		if g.Value != nil && g.Value.Min != nil {
			head += strconv.FormatFloat(*g.Value.Min, 'f', -1, 64)
		}
		parts = append(parts, head+"["+strings.Join(fs, " ")+"]")
	}
	if eq := q.Filters[GroupEquipment]; eq != nil {
		var ids []string
		for id := range eq.Filters {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			parts = append(parts, id+":"+strconv.FormatFloat(*eq.Filters[id].Min, 'f', -1, 64))
		}
	}
	return strings.Join(parts, " ")
}

func queryJSON(t *testing.T, q Query) string {
	t.Helper()
	b, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func labels(stats []LadderStat) []string {
	var out []string
	for _, s := range stats {
		out = append(out, s.Label)
	}
	return out
}

func indices(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// ladderCase is one search a ladder describes and the share of the user's
// non-key values (and defence and DPS totals) it asks for.
type ladderCase struct {
	fs          *FallbackSearch
	factor, dps float64 // the search's factor and its DPS totals' (spec 9.9)
}

// ladderCases is every search l can describe: the near search, the near
// search without each stat and without every suffix of Stats(), the subset
// of every prefix of Stats() (the empty one included) and the loose search;
// nil ones left out.
func ladderCases(l *Ladder) []ladderCase {
	var out []ladderCase
	add := func(s *FallbackSearch, factor, dps float64) {
		if s != nil {
			out = append(out, ladderCase{s, factor, dps})
		}
	}
	add(l.Near(), NearStatMinFactor, WeaponDPSFactor)
	n := len(l.Stats())
	for i := range n {
		add(l.NearWithout([]int{i}), NearStatMinFactor, WeaponDPSFactor)
	}
	for k := 0; k < n-1; k++ {
		var drop []int
		for i := k; i < n; i++ {
			drop = append(drop, i)
		}
		add(l.NearWithout(drop), NearStatMinFactor, WeaponDPSFactor)
	}
	for k := 0; k <= n; k++ {
		add(l.Subset(indices(k)), StatMinFactor, WeaponDPSFactor)
	}
	add(l.Loose(), RelaxedStatMinFactor, WeaponLooseDPSFactor)
	return out
}

// ladderSearches is the searches of ladderCases.
func ladderSearches(l *Ladder) []*FallbackSearch {
	var out []*FallbackSearch
	for _, c := range ladderCases(l) {
		out = append(out, c.fs)
	}
	return out
}

// checkLadderBasics: every search of p's ladder is an instant-buyout search,
// cheapest first, on any base, with the exact search's other filters (no
// item level; the defence totals at the search's stat factor, the DPS totals
// at its own DPS factor: WeaponDPSFactor, WeaponLooseDPSFactor on the loose
// search), one "and" group and a stat, defence or DPS filter; Kept and
// Dropped split Stats() in priority order.
func checkLadderBasics(t *testing.T, name string, item *parser.Item, p *Plan) int {
	t.Helper()
	l := p.Ladder
	want := p.Search.Query
	all := labels(l.Stats())
	n := 0
	for _, c := range ladderCases(l) {
		s := c.fs
		n++
		q := s.Search.Query
		at := fmt.Sprintf("%s: %s search %s", name, s.Kind, describeQuery(q))
		// A tablet keeps its base type.
		wantType := ""
		if IsTablet(item.Class) {
			wantType = want.Type
		}
		if q.Type != wantType || q.Name != "" || q.Term != "" {
			t.Errorf("%s: type %q name %q term %q", at, q.Type, q.Name, q.Term)
		}
		if q.Status == nil || q.Status.Option != StatusSecurable || s.Search.Sort.Price != "asc" {
			t.Errorf("%s: status %+v sort %+v", at, q.Status, s.Search.Sort)
		}
		if !hasValueFilters(&q) {
			t.Errorf("%s: no stat, defence or DPS filter", at)
		}
		for _, g := range q.Stats {
			if g.Type != "and" {
				t.Errorf("%s: a %q group", at, g.Type)
			}
		}
		if len(q.Stats) > 1 {
			t.Errorf("%s: %d stat groups", at, len(q.Stats))
		}
		// The exact search's filters; no item level (spec 7.5); the defence
		// totals at the search's stat factor and the DPS totals at its DPS
		// factor (c.dps). A search at the exact search's stat factor keeps
		// its totals: its DPS factor is then the exact search's too.
		exp := want.clone()
		if exp.Filters[GroupType] != nil {
			delete(exp.Filters[GroupType].Filters, "ilvl")
		}
		if c.factor != StatMinFactor && want.Filters[GroupEquipment] != nil {
			delete(exp.Filters, GroupEquipment)
			defenceFilters(&exp, item, c.factor)
			dpsFilters(&exp, item, c.dps, c.factor)
			socketFilter(&exp, item) // sockets above the class maximum: every search
		}
		// fractured_item only while a key or a kept stat is fractured.
		if g := exp.Filters[GroupMisc]; g != nil {
			delete(g.Filters, "fractured_item")
		}
		keptFractured := anyFractured(l.keys)
		for _, sc := range l.stats {
			keptFractured = keptFractured || sc.fractured && slices.Contains(s.Kept, sc.label())
		}
		if fracturable(item) && keptFractured {
			exp.SetFilter(GroupMisc, "fractured_item", BoolFilter(true))
		}
		if got, w := queryJSON(t, Query{Filters: q.Filters}), queryJSON(t, Query{Filters: exp.Filters}); got != w {
			t.Errorf("%s: filters\n%s\nwant\n%s", at, got, w)
		}
		// Kept + Dropped is Stats() split in priority order.
		kept := map[string]bool{}
		for _, k := range s.Kept {
			kept[k] = true
		}
		var gotKept, gotDropped []string
		for _, lb := range all {
			if kept[lb] {
				gotKept = append(gotKept, lb)
			} else {
				gotDropped = append(gotDropped, lb)
			}
		}
		if !reflect.DeepEqual(gotKept, s.Kept) || !reflect.DeepEqual(gotDropped, s.Dropped) {
			t.Errorf("%s: kept %q dropped %q, not a split of %q", at, s.Kept, s.Dropped, all)
		}
		// One stat filter per key and per kept stat.
		filters := 0
		for _, g := range q.Stats {
			filters += len(g.Filters)
		}
		if TabletUses(item) > 0 {
			filters-- // a tablet's uses remaining
		}
		if filters != len(l.keys)+len(s.Kept) {
			t.Errorf("%s: %d stat filters for %d keys and %d kept stats", at, filters, len(l.keys), len(s.Kept))
		}
		switch {
		case s.Kind == FallbackNear && (s.Dropped != nil || len(s.Kept) != len(all)):
			t.Errorf("%s: near search drops %q", at, s.Dropped)
		case s.Kind == FallbackBase && len(s.Dropped) != 0:
			t.Errorf("%s: base search drops %q", at, s.Dropped)
		case s.Kind == FallbackDrop && len(s.Dropped) == 0:
			t.Errorf("%s: drop search drops nothing", at)
		}
	}
	return n
}

// The ring of the bug report: rarity (valuable), lightning, total mana and
// total resistance in priority order, with their value units; no search
// keeps the base type. Near asks for 80 % of every stat.
func TestLadderRing(t *testing.T) {
	item := parseItem(t, skullWhorl)
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	l := p.Ladder
	if l == nil {
		t.Fatal("no ladder")
	}
	const (
		rarity = "27% increased Rarity of Items found"
		light  = "Adds 3 to 66 Lightning damage to Attacks"
		mana   = "+158 total maximum Mana"
		res    = "+83% total Elemental Resistance"
	)
	// Tier is the mods' own best tier (rarity T2: spec 7.3 keeps the
	// valuable bonus only for the weak rule). Units (spec 8.2, section 3
	// step 3): rarity two valuable T2 mods 2 × 1.5 × 0.85; lightning one T1
	// normal mod; mana one T2; the resistance total a T5 and a T2 suffix
	// and the implicit (unknown tier, 0.4).
	wantStats := []LadderStat{{Label: rarity, Valuable: true, Tier: 2, Units: 2.55}, {Label: light, Tier: 1, Units: 1},
		{Label: mana, Tier: 2, Units: 0.85}, {Label: res, Tier: 2, Units: 1.7}}
	got := l.Stats()
	for i := range got {
		got[i].Units = math.Round(got[i].Units*1e9) / 1e9
	}
	if !reflect.DeepEqual(got, wantStats) {
		t.Errorf("stats = %+v\nwant %+v", got, wantStats)
	}

	near := l.Near()
	if near == nil || near.Kind != FallbackNear || near.Search.Query.Type != "" || near.Dropped != nil ||
		!reflect.DeepEqual(near.Kept, []string{rarity, light, mana, res}) ||
		describeQuery(near.Search.Query) != "and[rar:22 light:27.6 mana:126 res:66]" {
		t.Fatalf("near = %s %+v", describeQuery(near.Search.Query), near)
	}
	short := l.NearWithout([]int{2})
	if short == nil || short.Kind != FallbackDrop || short.Search.Query.Type != "" || describeQuery(short.Search.Query) != "and[rar:22 light:27.6 res:66]" ||
		!reflect.DeepEqual(short.Kept, []string{rarity, light, res}) || !reflect.DeepEqual(short.Dropped, []string{mana}) {
		t.Errorf("near without mana = %s %+v", describeQuery(short.Search.Query), short)
	}
	if two := l.NearWithout([]int{2, 1, 2, 9}); two == nil || describeQuery(two.Search.Query) != "and[rar:22 res:66]" ||
		!reflect.DeepEqual(two.Dropped, []string{light, mana}) {
		t.Errorf("near without lightning and mana = %+v", two)
	}
	if same := l.NearWithout(nil); same == nil || same.Kind != FallbackNear || describeQuery(same.Search.Query) != describeQuery(near.Search.Query) {
		t.Errorf("near without nothing = %+v", same)
	}

	top2 := l.Subset([]int{0, 1})
	if top2 == nil || top2.Kind != FallbackDrop || top2.Search.Query.Type != "" || describeQuery(top2.Search.Query) != "and[rar:24 light:31.1]" ||
		!reflect.DeepEqual(top2.Kept, []string{rarity, light}) || !reflect.DeepEqual(top2.Dropped, []string{mana, res}) {
		t.Errorf("top 2 = %s %+v", describeQuery(top2.Search.Query), top2)
	}
	// The order of keep does not matter; the filters follow the priority.
	if other := l.Subset([]int{3, 0}); describeQuery(other.Search.Query) != "and[rar:24 res:75]" ||
		!reflect.DeepEqual(other.Kept, []string{rarity, res}) || !reflect.DeepEqual(other.Dropped, []string{light, mana}) {
		t.Errorf("subset {3, 0} = %s %+v", describeQuery(other.Search.Query), other)
	}
	all := l.Subset([]int{0, 1, 2, 3})
	if all == nil || all.Kind != FallbackBase || all.Search.Query.Type != "" || len(all.Dropped) != 0 ||
		describeQuery(all.Search.Query) != "and[rar:24 light:31.1 mana:142 res:75]" {
		t.Errorf("all = %+v", all)
	}
	loose := l.Loose()
	if loose == nil || loose.Kind != FallbackLoose || loose.Search.Query.Type != "" ||
		describeQuery(loose.Search.Query) != "and[rar:"+strconv.FormatFloat(statBound(27, RelaxedStatMinFactor), 'f', -1, 64)+"]" ||
		!reflect.DeepEqual(loose.Kept, []string{rarity}) || !reflect.DeepEqual(loose.Dropped, []string{light, mana, res}) {
		t.Errorf("loose = %s %+v", describeQuery(loose.Search.Query), loose)
	}
	// Every call is a fresh search: changing one does not change the ladder.
	top2.Search.Query.Stats[0].Filters = nil
	top2.Search.Query.Filters[GroupType].Filters["category"] = OptionFilter("x")
	if got := describeQuery(l.Subset([]int{0, 1}).Search.Query); got != "and[rar:24 light:31.1]" {
		t.Errorf("subset after a change = %q", got)
	}
	if got := l.Subset([]int{0, 1}).Search.Query.Filters[GroupType].Filters["category"].Option; got != "accessory.ring" {
		t.Errorf("category after a change = %q", got)
	}
	checkLadderBasics(t, "ring", item, p)
}

// Key mods, the category and the defence totals survive every search; keys stay at 90 %, the
// defence of the near and loose searches goes to 80 %. fractured_item stays while the search
// keeps the fractured life total.
func TestLadderKeepsKeysAndFilters(t *testing.T) {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	item := &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityRare, BaseType: "Sandsworn Sandals", ItemLevel: 83, FracturedItem: true,
		Properties: map[string]float64{"Evasion Rating": 187, "Energy Shield": 64},
		Mods: []parser.Mod{
			tiered(parser.ModFractured, P, "", 4, "+120 to maximum Life"),
			tiered(E, P, "", 1, "30% increased Movement Speed"),
			prioMod(idAccuracy, 1), prioMod(idSpell, 2),
			tiered(E, S, "", 3, "15% increased Cast Speed"), tiered(E, S, "", 4, "20% increased Critical Hit Chance"),
			tiered(E, S, "", 5, "20% increased Mana Regeneration Rate"),
		}}
	p := BuildQuery(item, shapeMatcher(), fakeGame{})
	l := p.Ladder
	if l == nil || len(l.Stats()) != 6 || l.Near() == nil {
		t.Fatalf("ladder = %+v", l)
	}
	cases := ladderCases(l)
	cases = append(cases, ladderCase{l.Subset([]int{5}), StatMinFactor, WeaponDPSFactor}, ladderCase{l.Subset([]int{1, 4}), StatMinFactor, WeaponDPSFactor})
	for _, c := range cases {
		s := c.fs
		at := fmt.Sprintf("%s: %s", s.Kind, describeQuery(s.Search.Query))
		q := s.Search.Query
		f := filterByID(q.Stats, "pseudo.pseudo_increased_movement_speed")
		if f == nil || *f.Value.Min != StatBound(30) || q.Stats[0].Type != "and" || q.Stats[0].Filters[0].ID != "pseudo.pseudo_increased_movement_speed" {
			t.Errorf("%s: key filter = %+v", at, f)
		}
		keepsLife := slices.ContainsFunc(s.Kept, func(k string) bool { return strings.Contains(k, "maximum Life") })
		if fi := q.Filters[GroupMisc].Filters["fractured_item"]; (fi.Option == "true") != keepsLife {
			t.Errorf("%s: fractured_item = %+v, keeps the fractured life %v", at, fi, keepsLife)
		}
		if cat := q.Filters[GroupType].Filters["category"]; cat.Option != "armour.boots" {
			t.Errorf("%s: category = %+v", at, cat)
		}
		// At 20 % quality (spec 7.1): 187 × 1.2 = 224.4 and 64 × 1.2 = 76.8.
		ev, es := 202.0, 69.1 // × 0.9
		if c.factor != StatMinFactor {
			ev, es = 179.5, 61.4 // × 0.8
		}
		eq := q.Filters[GroupEquipment]
		if eq == nil || *eq.Filters["ev"].Min != ev || *eq.Filters["es"].Min != es {
			t.Errorf("%s: defence totals = %+v", at, eq)
		}
	}
	checkLadderBasics(t, "boots", item, p)
}

// A ladder for rare / magic gear with a stat, defence or DPS filter and a known
// category only.
func TestLadderNil(t *testing.T) {
	none := map[string]bool{
		"currency_divine": true, "currency_exalted": true, "omen_exchange": true, "currency_unknown_search": true,
		"unique_corrupted_twice": true, "unique_plain": true, "unique_unidentified": true,
		"gem_level_quality": true, "waystone_magic_t6": true, "waystone_corrupted_t15": true,
		"normal_base_superior": true, "rare_unidentified": true,
	}
	for _, tc := range queryCases() {
		p := BuildQuery(tc.item, testMatcher, fakeGame{})
		if got := p.Ladder != nil; got == none[tc.name] {
			t.Errorf("%s: ladder %v", tc.name, got)
		}
	}
	// Gear without a known category.
	for _, tc := range queryCases() {
		if tc.name == "rare_ring_plain" {
			if p := BuildQuery(tc.item, testMatcher, nil); p.Ladder != nil {
				t.Errorf("no category: ladder %+v", p.Ladder)
			}
		}
	}
	// A normal item with a stat filter.
	normal := &parser.Item{Class: "Rings", Rarity: parser.RarityNormal, BaseType: "Sapphire Ring", ItemLevel: 82,
		Mods: []parser.Mod{tiered(parser.ModEnchant, "", "", 1, "+5 to Strength")}}
	if p := BuildQuery(normal, fakeMatcher{"enchant|+5 to Strength": mt("enchant", "stat_4080418644", 5)}, fakeGame{}); p.Ladder != nil {
		t.Errorf("normal ring: ladder %+v", p.Ladder)
	}
	// A rare without a stat, defence or DPS filter (every mod weak).
	weak := &parser.Item{Advanced: true, Class: "Rings", Rarity: parser.RarityRare, BaseType: "Sapphire Ring", ItemLevel: 82,
		Mods: []parser.Mod{prioMod(idAccuracy, 7), prioMod(idSpell, 8)}}
	if p := BuildQuery(weak, prioMatcher, fakeGame{}); len(p.Search.Query.Stats) != 0 || p.Ladder != nil {
		t.Errorf("weak rare: stats %v, ladder %+v", groupIDs(p.Search.Query.Stats), p.Ladder)
	}
}

// With nothing to search, Subset and Loose describe no search; a nil ladder
// describes nothing at all.
func TestLadderSubsetEmpty(t *testing.T) {
	var none *Ladder
	if none.Stats() != nil || none.Near() != nil || none.NearWithout([]int{0}) != nil || none.Subset(nil) != nil || none.Loose() != nil {
		t.Error("nil ladder describes a search")
	}
	item := prioRing()
	exact := newSearchRequest()
	exact.Query.Type = "Topaz Ring"
	exact.Query.SetFilter(GroupType, "category", OptionFilter("accessory.ring"))
	l := newLadder(exact, item, statSelection{})
	if len(l.Stats()) != 0 || l.Near() != nil {
		t.Errorf("stats %+v, near %+v", l.Stats(), l.Near())
	}
	if s := l.Subset(nil); s != nil {
		t.Errorf("Subset(nil) = %s", describeQuery(s.Search.Query))
	}
	if s := l.Loose(); s != nil {
		t.Errorf("Loose() = %s", describeQuery(s.Search.Query))
	}
	// A key mod alone is a search: keys only, on any base (kind base).
	key := tiered(parser.ModExplicit, parser.AffixSuffix, "", 3, "+3 to Level of all Projectile Skills")
	p := BuildQuery(prioRing(key), shapeMatcher(), fakeGame{})
	if s := p.Ladder.Subset(nil); s == nil || s.Kind != FallbackBase || describeQuery(s.Search.Query) != "and[proj:3]" || s.Search.Query.Type != "" {
		t.Errorf("key only: Subset(nil) = %+v", s)
	}
	if s := p.Ladder.Loose(); s == nil || describeQuery(s.Search.Query) != "and[proj:3]" {
		t.Errorf("key only: Loose() = %+v", s)
	}
	// Near: the key at 90 % as always.
	if s := p.Ladder.Near(); s == nil || s.Kind != FallbackNear || describeQuery(s.Search.Query) != "and[proj:3]" {
		t.Errorf("key only: Near() = %+v", s)
	}
	// Out-of-range and repeated indices are ignored.
	if s := p.Ladder.Subset([]int{0, 0, -1, 5}); s == nil || describeQuery(s.Search.Query) != "and[proj:3]" {
		t.Errorf("key only: Subset(junk) = %+v", s)
	}
}

// An item without pseudo-capable mods (the implicit resistance is not
// searched, so it makes no total either): Near is the exact search's stats
// at 80 % on any base.
func TestLadderNearWithoutTotals(t *testing.T) {
	item := parseItem(t, `Item Class: Rings
Rarity: Rare
Skull Whorl
Topaz Ring
--------
Item Level: 75
--------
{ Implicit Modifier — Elemental, Lightning, Resistance }
+23(20-30)% to Lightning Resistance
--------
{ Prefix Modifier "Electrocuting" (Tier: 1) — Damage, Elemental, Lightning, Attack }
Adds 3(1-4) to 66(60-71) Lightning damage to Attacks
{ Prefix Modifier "Collector's" (Tier: 2) }
14(12-15)% increased Rarity of Items found
`)
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	if got := describeQuery(p.Search.Query); got != "and[rar:13 light:31.1]" {
		t.Fatalf("exact = %q", got)
	}
	if near := p.Ladder.Near(); near == nil || describeQuery(near.Search.Query) != "and[rar:11 light:27.6]" || near.Search.Query.Type != "" {
		t.Fatalf("near = %+v", near)
	}
	if got := labels(p.Ladder.Stats()); !reflect.DeepEqual(got, []string{"14% increased Rarity of Items found", "Adds 3 to 66 Lightning damage to Attacks"}) {
		t.Errorf("stats = %q", got)
	}
	checkLadderBasics(t, "ring", item, p)
}

// Every search of every ladder: no count group, only listed stat ids, no
// base type, the exact search's filters, never
// without a stat, defence or DPS filter. The exact search of every plan has no
// count group either.
func TestLadderNoCountNoBase(t *testing.T) {
	listed := snapshotStatIDs(t)
	valid := validFilters(t)
	check := func(name string, item *parser.Item, p *Plan, real bool) (ladders, searches int) {
		t.Helper()
		if p == nil || p.Kind != KindSearch {
			return 0, 0
		}
		// Every filter (the equipment ones included) is in filters.json.
		validateSearch(t, name, p.Search, valid)
		for _, s := range ladderSearches(p.Ladder) {
			validateSearch(t, fmt.Sprintf("%s (%s)", name, s.Kind), s.Search, valid)
		}
		for _, g := range p.Search.Query.Stats {
			if g.Type != "and" {
				t.Errorf("%s: exact search has a %q group: %s", name, g.Type, describeQuery(p.Search.Query))
			}
		}
		if p.Ladder == nil {
			return 0, 0
		}
		for _, s := range ladderSearches(p.Ladder) {
			if !real {
				continue
			}
			for _, g := range s.Search.Query.Stats {
				for _, f := range g.Filters {
					if !listed[f.ID] {
						t.Errorf("%s: %s search uses unlisted stat %s", name, s.Kind, f.ID)
					}
				}
			}
		}
		return 1, checkLadderBasics(t, name, item, p)
	}
	ix := snapshotIndex(t)
	game := snapshotGame(t)
	ladders, searches := 0, 0
	for _, path := range clipboardFixtures(t) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		item, err := parser.Parse(string(b))
		if err != nil || item == nil {
			continue
		}
		l, s := check(filepath.Base(path), item, BuildQuery(item, ix, game), true)
		ladders, searches = ladders+l, searches+s
	}
	for _, tc := range queryCases() {
		l, s := check(tc.name, tc.item, BuildQuery(tc.item, testMatcher, fakeGame{}), false)
		ladders, searches = ladders+l, searches+s
	}
	t.Logf("%d plans with a ladder, %d ladder searches checked", ladders, searches)
	if ladders < 10 {
		t.Errorf("only %d plans with a ladder: the fixtures should exercise more", ladders)
	}
}

// ladderGolden is a plan's ladder as its golden file shows it.
type ladderGolden struct {
	Stats []LadderStat    `json:"stats"`
	Near  *FallbackSearch `json:"near"`
	Top2  *FallbackSearch `json:"top2"`
	All   *FallbackSearch `json:"all"`
	Loose *FallbackSearch `json:"loose"`
}

// ladderJSON is l as <name>.ladder.json shows it; nil for no ladder.
func ladderJSON(t *testing.T, l *Ladder) []byte {
	t.Helper()
	if l == nil {
		return nil
	}
	n := len(l.Stats())
	g := ladderGolden{Stats: l.Stats(), Near: l.Near(), All: l.Subset(indices(n)), Loose: l.Loose()}
	if n >= 2 {
		g.Top2 = l.Subset([]int{0, 1})
	}
	b, err := json.MarshalIndent(g, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(b, '\n')
}

// Spec 7.5: the ladder's searches carry no item level filter; the exact
// search keeps the item level band.
func TestLadderNoItemLevel(t *testing.T) {
	m := fakeMatcher{"explicit|+40% to Cold Resistance": mt("explicit", "stat_4220027924", 40)}
	for k, v := range prioMatcher {
		m[k] = v
	}
	item := prioRing(prioMod(idRarity, 1), prioMod(idSpell, 1), prioMod(idCast, 2),
		tiered(parser.ModExplicit, parser.AffixSuffix, "", 2, "+40% to Cold Resistance"))
	p := BuildQuery(item, m, fakeGame{})
	ilvl := func(q Query) (float64, bool) {
		f, ok := q.Filters[GroupType].Filters["ilvl"]
		if !ok || f.Min == nil {
			return 0, false
		}
		return *f.Min, true
	}
	if v, ok := ilvl(p.Search.Query); !ok || v != 82 {
		t.Errorf("exact: ilvl %v %v, want 82", v, ok)
	}
	n := len(p.Ladder.Stats())
	for name, s := range map[string]*FallbackSearch{"near": p.Ladder.Near(), "near without one": p.Ladder.NearWithout([]int{0}),
		"top 1": p.Ladder.Subset([]int{0}), "all": p.Ladder.Subset(indices(n)), "loose": p.Ladder.Loose()} {
		q := s.Search.Query
		if v, ok := ilvl(q); ok {
			t.Errorf("%s: ilvl %v", name, v)
		}
		if g := q.Filters[GroupType]; g == nil || g.Filters["category"].Option != "accessory.ring" || g.Filters["rarity"].Option != "nonunique" {
			t.Errorf("%s: type filters %+v", name, g)
		}
	}
}

// Narrower: every listing matching y also matches x (spec section 3,
// "Budget and the deep path").
func TestNarrower(t *testing.T) {
	p := BuildQuery(parseItem(t, skullWhorl), snapshotIndex(t), snapshotGame(t))
	l := p.Ladder
	near, all := l.Near().Search, l.Subset([]int{0, 1, 2, 3}).Search
	two := l.NearWithout([]int{1, 2}).Search // rarity and resistance at 80 %
	for _, c := range []struct {
		name string
		y, x *SearchRequest
		want bool
	}{
		{"a search is within itself", near, near, true},
		{"every stat at 90 % within every stat at 80 %", all, near, true},
		{"80 % not within 90 %", near, all, false},
		{"the same stats at 90 %", l.Subset([]int{0, 3}).Search, two, true},
		{"one stat more", l.Subset([]int{0, 1, 3}).Search, two, true},
		{"a stat only in x", l.Subset([]int{0, 1}).Search, two, false},
		{"x has a base type", all, p.Search, false},
		{"y has a base type", withType(all, "Topaz Ring"), near, false},
		{"x has a base type, y the same", withType(all, "Topaz Ring"), withType(near, "Topaz Ring"), false},
		{"another state filter", withFilter(all, GroupMisc, "corrupted", BoolFilter(true)), near, false},
		{"nil", nil, near, false},
	} {
		if got := Narrower(c.y, c.x); got != c.want {
			t.Errorf("%s: Narrower = %v, want %v\ny %s\nx %s", c.name, got, c.want, describeQuery(safeQuery(c.y)), describeQuery(safeQuery(c.x)))
		}
	}

	// Defence totals: 90 % is within 80 %, not the other way round; a
	// listing that must have a total x does not ask for is not within it.
	boots := BuildQuery(bootsItem(), shapeMatcher(), fakeGame{}).Ladder
	if !Narrower(boots.Subset([]int{0, 1}).Search, boots.NearWithout([]int{2, 3, 4, 5}).Search) {
		t.Error("boots: 90 % defences not within 80 %")
	}
	if Narrower(boots.NearWithout([]int{2, 3, 4, 5}).Search, boots.Subset([]int{0, 1}).Search) {
		t.Error("boots: 80 % defences within 90 %")
	}
	noDefence := boots.Near().Search
	noDefence.Query.Filters = maps.Clone(noDefence.Query.Filters)
	delete(noDefence.Query.Filters, GroupEquipment)
	if !Narrower(boots.Near().Search, noDefence) || Narrower(noDefence, boots.Near().Search) {
		t.Error("boots: a defence filter only in y must be narrower, only in x not")
	}

	// Attacks per second is an equipment minimum like the others (spec
	// 7.2b): aps ≥ 1.65 is within aps ≥ 1.56, not the other way round.
	b, err := os.ReadFile(filepath.Join("testdata", "items", "warstaff_onslaught_song.txt"))
	if err != nil {
		t.Fatal(err)
	}
	staff := BuildQuery(parseItem(t, string(b)), snapshotIndex(t), snapshotGame(t)).Ladder
	fast, slow := staff.Subset([]int{0}).Search, staff.Loose().Search
	if !Narrower(fast, slow) || Narrower(slow, fast) {
		t.Errorf("staff: 90 %% with aps within 80 %%: %v\ny %s\nx %s", Narrower(fast, slow), describeQuery(fast.Query), describeQuery(slow.Query))
	}
	if Narrower(withFilter(fast, GroupEquipment, "aps", RangeFilter(F(1.5), nil)), slow) {
		t.Error("staff: aps ≥ 1.5 within aps ≥ 1.56")
	}
}

func withType(r *SearchRequest, typ string) *SearchRequest {
	c := *r
	c.Query = r.Query.clone()
	c.Query.Type = typ
	return &c
}

func withFilter(r *SearchRequest, group, id string, f Filter) *SearchRequest {
	c := *r
	c.Query = r.Query.clone()
	c.Query.SetFilter(group, id, f)
	return &c
}

func safeQuery(r *SearchRequest) Query {
	if r == nil {
		return Query{}
	}
	return r.Query
}

// bootsItem is the boots of TestLadderKeepsKeysAndFilters.
func bootsItem() *parser.Item {
	E, P, S := parser.ModExplicit, parser.AffixPrefix, parser.AffixSuffix
	return &parser.Item{Advanced: true, Class: "Boots", Rarity: parser.RarityRare, BaseType: "Sandsworn Sandals", ItemLevel: 83, FracturedItem: true,
		Properties: map[string]float64{"Evasion Rating": 187, "Energy Shield": 64},
		Mods: []parser.Mod{
			tiered(parser.ModFractured, P, "", 4, "+120 to maximum Life"),
			tiered(E, P, "", 1, "30% increased Movement Speed"),
			prioMod(idAccuracy, 1), prioMod(idSpell, 2),
			tiered(E, S, "", 3, "15% increased Cast Speed"), tiered(E, S, "", 4, "20% increased Critical Hit Chance"),
			tiered(E, S, "", 5, "20% increased Mana Regeneration Rate"),
		}}
}
