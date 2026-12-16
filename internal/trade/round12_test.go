package trade

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
)

// A6: "#% increased Critical Hit Chance" on a weapon whose Critical Hit
// Chance is 0 does nothing: it is trash (not searched, not a ladder stat),
// and Rapture Roar's plan then reaches a search with its DPS totals alone
// (the core: its one other stat is minor).
func TestDeadLocalCritNotSearched(t *testing.T) {
	item := fixtureItem(t, "warstaff_rapture_roar")
	if v, ok := item.Properties["Critical Hit Chance"]; !ok || v != 0 {
		t.Fatalf("Critical Hit Chance property %v, %v; want 0, present", v, ok)
	}
	const crit = "28% increased Critical Hit Chance"
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	if !slices.Contains(p.Mods.Trash, crit) {
		t.Errorf("trash %q, want %q in it", p.Mods.Trash, crit)
	}
	if p.Ladder == nil {
		t.Fatal("no ladder")
	}
	for _, s := range p.Ladder.Stats() {
		if strings.Contains(s.Label, "Critical Hit Chance") {
			t.Errorf("ladder stat %q", s.Label)
		}
	}
	if b, _ := json.Marshal(p.Search); strings.Contains(string(b), "stat_2375316951") {
		t.Errorf("the exact search asks for the dead crit: %s", b)
	}
	core := p.Ladder.Subset(nil)
	if core == nil || len(core.Kept) != 0 || core.Search.Query.Filters[GroupEquipment] == nil ||
		core.Search.Query.Filters[GroupEquipment].Filters["dps"].Min == nil {
		t.Fatalf("the core search is not the DPS totals alone: %+v", core)
	}

	// The same line on a weapon that can crit, and a flat crit line on this
	// one, are searched as before.
	for _, c := range []struct {
		name string
		crit float64
		text string
	}{
		{"a weapon with 5 % base crit", 5, crit},
		{"a flat crit line", 0, "+1.5% to Critical Hit Chance"},
	} {
		it := fixtureItem(t, "warstaff_rapture_roar")
		it.Properties["Critical Hit Chance"] = c.crit
		for i := range it.Mods {
			if it.Mods[i].Text == crit {
				it.Mods[i].Text = c.text
				it.Mods[i].Values = []float64{1.5}
				if c.text == crit {
					it.Mods[i].Values = []float64{28}
				}
			}
		}
		p := BuildQuery(it, snapshotIndex(t), snapshotGame(t))
		if slices.Contains(p.Mods.Trash, c.text) {
			t.Errorf("%s: %q is trash", c.name, c.text)
		}
	}
	if !IsLocalCritText(crit) || !IsLocalCritText("12% reduced Critical Hit Chance") || IsLocalCritText("+1.5% to Critical Hit Chance") ||
		IsLocalCritText("30% increased Critical Hit Chance for Spells") {
		t.Error("IsLocalCritText")
	}
}

// B1: a corrupted item's quality is what it is: its defence and DPS
// thresholds are not scaled to 20 % quality (the trade site does not scale
// corrupted items: probe cq_bow_q0, extended.pdps = the shown physical
// DPS). Uncorrupted items are unchanged.
func TestCorruptedQualityAsIs(t *testing.T) {
	bow := func(corrupted, twice bool) *parser.Item {
		return &parser.Item{Class: "Bows", Rarity: parser.RarityRare, BaseType: "Warmonger Bow", ItemLevel: 80, Advanced: true,
			Corrupted: corrupted, TwiceCorrupted: twice,
			Properties: map[string]float64{"Physical Damage": 241.5, "Attacks per Second": 1.35}}
	}
	min := func(q Query, id string) float64 {
		g := q.Filters[GroupEquipment]
		if g == nil || g.Filters[id].Min == nil {
			t.Fatalf("no %s filter in %+v", id, q.Filters)
		}
		return *g.Filters[id].Min
	}
	pdps := 241.5 * 1.35
	for _, c := range []struct {
		name             string
		corrupted, twice bool
		want             float64
	}{
		{"uncorrupted", false, false, statBound(pdps*1.2, WeaponDPSFactor)},
		{"corrupted", true, false, statBound(pdps, WeaponDPSFactor)},
		{"twice corrupted", false, true, statBound(pdps, WeaponDPSFactor)},
	} {
		p := BuildQuery(bow(c.corrupted, c.twice), nil, fakeGame{})
		if got := min(p.Search.Query, "dps"); got != c.want {
			t.Errorf("%s bow: dps ≥ %v, want %v", c.name, got, c.want)
		}
		if p.Ladder != nil {
			if got := min(p.Ladder.Near().Search.Query, "pdps"); got != c.want {
				t.Errorf("%s bow, near: pdps ≥ %v, want %v", c.name, got, c.want)
			}
		}
	}
	chest := func(corrupted bool) *parser.Item {
		return &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Sacrificial Regalia", ItemLevel: 80, Advanced: true,
			Corrupted: corrupted, Properties: map[string]float64{"Energy Shield": 300}}
	}
	if got, want := min(BuildQuery(chest(true), nil, fakeGame{}).Search.Query, "es"), statBound(300, StatMinFactor); got != want {
		t.Errorf("corrupted chest: es ≥ %v, want %v", got, want)
	}
	if got, want := min(BuildQuery(chest(false), nil, fakeGame{}).Search.Query, "es"), statBound(360, StatMinFactor); got != want {
		t.Errorf("chest: es ≥ %v, want %v", got, want)
	}
}

// ---- a socket above the class maximum ----

// socketMin is q's total_augment_sockets minimum (0 without the filter).
func socketMin(q Query) float64 {
	if g := q.Filters[GroupEquipment]; g != nil {
		if f, ok := g.Filters["total_augment_sockets"]; ok && f.Min != nil {
			return *f.Min
		}
	}
	return 0
}

func TestClassMaxSockets(t *testing.T) {
	for class, want := range map[string]int{
		"Body Armours": 2, "Bows": 2, "Crossbows": 2, "Quarterstaves": 2, "Staves": 2, "Talismans": 2,
		"Two Hand Maces": 2, "Two Hand Swords": 2, "Two Hand Axes": 2,
		"Helmets": 1, "Gloves": 1, "Boots": 1, "Shields": 1, "Bucklers": 1, "Foci": 1, "One Hand Maces": 1,
		"One Hand Swords": 1, "One Hand Axes": 1, "Spears": 1, "Flails": 1, "Wands": 1, "Sceptres": 1, "Claws": 1, "Daggers": 1,
		"Rings": 0, "Amulets": 0, "Belts": 0, "Quivers": 0, "Jewels": 0, "Tablet": 0, "": 0,
	} {
		if got := ClassMaxSockets(class); got != want {
			t.Errorf("%q: %d, want %d", class, got, want)
		}
	}
	if ExtraSockets("Body Armours", 3) != 1 || ExtraSockets("Helmets", 1) != 0 || ExtraSockets("Rings", 0) != 0 || ExtraSockets("Helmets", 0) != 0 {
		t.Error("ExtraSockets")
	}
}

// An item with a socket above its class maximum asks for its sockets on
// every search, like a key: the exact search, every ladder rung, the
// unique search; an item at or below the maximum never, corrupted or not.
func TestSocketFilterAboveClassMax(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	suit := fixtureItem(t, "chest_victory_suit_corrupted_3s")
	if suit.RuneSockets != 3 || !suit.Corrupted {
		t.Fatalf("suit: %d sockets, corrupted %v", suit.RuneSockets, suit.Corrupted)
	}
	p := BuildQuery(suit, ix, game)
	if got := socketMin(p.Search.Query); got != 3 {
		t.Errorf("suit exact: sockets ≥ %v, want 3", got)
	}
	if p.Ladder == nil {
		t.Fatal("suit: no ladder")
	}
	l := p.Ladder
	searches := map[string]*FallbackSearch{"near": l.Near(), "loose": l.Loose(), "subset nil": l.Subset(nil)}
	for i := range l.Stats() {
		searches[fmt.Sprintf("without %d", i)] = l.NearWithout([]int{i})
		searches[fmt.Sprintf("top %d", i)] = l.Subset(topN(i))
	}
	for name, fs := range searches {
		if fs == nil {
			continue
		}
		if got := socketMin(fs.Search.Query); got != 3 {
			t.Errorf("suit %s: sockets ≥ %v, want 3", name, got)
		}
	}
	// The same suit uncorrupted: the filter too (any item); with two
	// sockets (its class maximum), corrupted or not: none.
	unc := *suit
	unc.Corrupted = false
	if got := socketMin(BuildQuery(&unc, ix, game).Search.Query); got != 3 {
		t.Errorf("uncorrupted suit with 3: sockets ≥ %v, want 3", got)
	}
	two := unc
	two.RuneSockets = 2
	p2 := BuildQuery(&two, ix, game)
	if got := socketMin(p2.Search.Query); got != 0 {
		t.Errorf("suit with 2: sockets ≥ %v, want none", got)
	}
	if p2.Ladder != nil && p2.Ladder.Near() != nil && socketMin(p2.Ladder.Near().Search.Query) != 0 {
		t.Error("suit with 2: near asks for sockets")
	}
	// The unique helmet: two sockets on a class with one.
	howl := fixtureItem(t, "unique_alphas_howl_corrupted_2s")
	ph := BuildQuery(howl, ix, game)
	if got := socketMin(ph.Search.Query); got != 2 || ph.Search.Query.Name != "Alpha's Howl" {
		t.Errorf("howl: sockets ≥ %v (name %q), want 2", got, ph.Search.Query.Name)
	}
	// One socket fewer: at the class maximum, no filter.
	if fs := ph.FewerSockets; fs == nil || fs.Kind != FallbackSockets || socketMin(fs.Search.Query) != 0 || fs.Search.Query.Name != "Alpha's Howl" || fs.Sockets != 2 {
		t.Errorf("howl, one socket fewer: %+v", fs)
	}
	// A corrupted helmet with one socket: no filter, no fewer-sockets search.
	one := *howl
	one.RuneSockets = 1
	if p := BuildQuery(&one, ix, game); socketMin(p.Search.Query) != 0 || p.FewerSockets != nil {
		t.Errorf("howl with 1: sockets ≥ %v, fewer %v", socketMin(p.Search.Query), p.FewerSockets)
	}
	// A unique body armour with 4 sockets: one fewer is still above the
	// maximum, so the fallback asks for 3.
	four := *howl
	four.Class, four.RuneSockets = "Body Armours", 4
	if fs := BuildQuery(&four, ix, game).FewerSockets; fs == nil || socketMin(fs.Search.Query) != 3 {
		t.Errorf("4 sockets on a body armour: fewer %+v", fs)
	}
	// The socket filter is not a value filter: a Normal base with three
	// sockets is still priced by its exact item level, with no ladder.
	base := &parser.Item{Class: "Body Armours", Rarity: parser.RarityNormal, BaseType: "Flowing Raiment", ItemLevel: 76, RuneSockets: 3,
		Properties: map[string]float64{"Energy Shield": 150}}
	pb := BuildQuery(base, ix, game)
	if g := pb.Search.Query.Filters[GroupType]; g == nil || *g.Filters["ilvl"].Min != 76 || socketMin(pb.Search.Query) != 3 || pb.Ladder != nil {
		t.Errorf("normal base: %+v, ladder %v", pb.Search.Query.Filters, pb.Ladder != nil)
	}
}

// topN is 0 … n−1.
func topN(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// B2's plans as golden files (addendum): a corrupted rare body armour with
// three sockets and a corrupted unique helmet with two ask for them on
// every search (the unique's search with one socket fewer has none); the
// same body armour uncorrupted with two (its class maximum) and the
// helmet corrupted with one ask for none.
func TestSocketPlanGolden(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	for _, c := range []struct {
		name string
		min  float64
	}{
		{"chest_victory_suit_corrupted_3s", 3}, {"unique_alphas_howl_corrupted_2s", 2},
		{"chest_victory_suit_2s", 0}, {"unique_alphas_howl_corrupted_1s", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := BuildQuery(fixtureItem(t, c.name), ix, game)
			if got := socketMin(p.Search.Query); got != c.min {
				t.Errorf("sockets ≥ %v, want %v", got, c.min)
			}
			checkGolden(t, c.name+".json", planJSON(t, p))
			checkGolden(t, c.name+".ladder.json", ladderJSON(t, p.Ladder))
			var fewer []byte
			if p.FewerSockets != nil {
				fewer = planJSON(t, &Plan{Kind: KindSearch, Search: p.FewerSockets.Search})
			}
			checkGolden(t, c.name+".fewer.json", fewer)
		})
	}
}

// ---- quality above 20 % on a crafting base ----

func qualityMin(q Query) float64 {
	if g := q.Filters[GroupType]; g != nil {
		if f, ok := g.Filters["quality"]; ok && f.Min != nil {
			return *f.Min
		}
	}
	return 0
}

// A Normal or Magic item with quality above 20 % asks for it on every
// search; at 20 % or below, and on a rare or a unique, no quality filter.
func TestQualityAboveTwentyOnBases(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	chest := func(r parser.Rarity, q int) *parser.Item {
		it := fixtureItem(t, "chest_victory_suit_2s")
		it.Rarity, it.Quality = r, q
		if r != parser.RarityRare {
			it.Name = ""
		}
		if r == parser.RarityNormal {
			it.Mods = nil
		}
		return it
	}
	for _, c := range []struct {
		r    parser.Rarity
		q    int
		want float64
	}{
		{parser.RarityNormal, 27, 27}, {parser.RarityMagic, 21, 21}, {parser.RarityNormal, 20, 0},
		{parser.RarityMagic, 15, 0}, {parser.RarityRare, 27, 0},
	} {
		p := BuildQuery(chest(c.r, c.q), ix, game)
		if got := qualityMin(p.Search.Query); got != c.want {
			t.Errorf("%s at %d %%: quality ≥ %v, want %v", c.r, c.q, got, c.want)
		}
		if p.Ladder != nil {
			for _, fs := range []*FallbackSearch{p.Ladder.Near(), p.Ladder.Loose(), p.Ladder.Subset(nil)} {
				if fs != nil && qualityMin(fs.Search.Query) != c.want {
					t.Errorf("%s at %d %%, %s: quality ≥ %v, want %v", c.r, c.q, fs.Kind, qualityMin(fs.Search.Query), c.want)
				}
			}
		}
	}
	// The unique helmet at 27 %: none either.
	howl := fixtureItem(t, "unique_alphas_howl_corrupted_1s")
	howl.Quality = 27
	if got := qualityMin(BuildQuery(howl, ix, game).Search.Query); got != 0 {
		t.Errorf("unique at 27 %%: quality ≥ %v", got)
	}
}

// ---- a corrupted skill gem's sockets and level ----

// A corrupted gem can gain neither sockets nor levels: its search asks for
// at least its sockets and exactly its level. Uncorrupted: gem_level ≥ its
// level and no socket filter, as before.
func TestCorruptedGemSocketsAndLevel(t *testing.T) {
	corr := fixtureItem(t, "gem_herald_of_ice_corrupted")
	if !corr.Corrupted || corr.GemSockets != 4 || corr.GemLevel != 18 {
		t.Fatalf("gem: corrupted %v, %d sockets, level %d", corr.Corrupted, corr.GemSockets, corr.GemLevel)
	}
	misc := func(p *Plan, id string) Filter {
		g := p.Search.Query.Filters[GroupMisc]
		if g == nil {
			return Filter{}
		}
		return g.Filters[id]
	}
	p := BuildQuery(corr, nil, fakeGame{})
	if f := misc(p, "gem_sockets"); f.Min == nil || *f.Min != 4 || f.Max != nil {
		t.Errorf("corrupted: gem_sockets %+v, want ≥ 4", f)
	}
	if f := misc(p, "gem_level"); f.Min == nil || *f.Min != 18 || f.Max == nil || *f.Max != 18 {
		t.Errorf("corrupted: gem_level %+v, want exactly 18", f)
	}
	unc := *corr
	unc.Corrupted = false
	p = BuildQuery(&unc, nil, fakeGame{})
	if f, ok := p.Search.Query.Filters[GroupMisc].Filters["gem_sockets"]; ok {
		t.Errorf("uncorrupted: gem_sockets %+v", f)
	}
	if f := misc(p, "gem_level"); f.Min == nil || *f.Min != 18 || f.Max != nil {
		t.Errorf("uncorrupted: gem_level %+v, want ≥ 18", f)
	}
}

// ---- tablets ----

// usesMin is q's uses-remaining minimum (0 without it).
func usesMin(q Query) float64 {
	for _, g := range q.Stats {
		for _, f := range g.Filters {
			if f.ID == PseudoUsesRemaining && f.Value != nil && f.Value.Min != nil {
				return *f.Value.Min
			}
		}
	}
	return 0
}

// Every tablet search keeps the base type and asks for ceil(uses × the
// search's factor) uses; none filters the item level.
func TestTabletSearches(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	tab := fixtureItem(t, "tablet_planar_challenge")
	if got := TabletUses(tab); got != 17 {
		t.Fatalf("uses %d, want 17", got)
	}
	p := BuildQuery(tab, ix, game)
	check := func(what string, q Query, factor float64) {
		t.Helper()
		if q.Type != "Delirium Precursor Tablet" {
			t.Errorf("%s: type %q", what, q.Type)
		}
		if g := q.Filters[GroupType]; g != nil {
			if _, ok := g.Filters["ilvl"]; ok {
				t.Errorf("%s: an item level filter", what)
			}
		}
		if got, want := usesMin(q), math.Ceil(17*factor-1e-9); got != want {
			t.Errorf("%s: uses ≥ %v, want %v", what, got, want)
		}
	}
	check("exact", p.Search.Query, StatMinFactor)
	if p.Ladder == nil {
		t.Fatal("no ladder")
	}
	l := p.Ladder
	check("near", l.Near().Search.Query, NearStatMinFactor)
	check("loose", l.Loose().Search.Query, RelaxedStatMinFactor)
	check("subset nil", l.Subset(nil).Search.Query, StatMinFactor)
	for i := range l.Stats() {
		check(fmt.Sprintf("without %d", i), l.NearWithout([]int{i}).Search.Query, NearStatMinFactor)
	}
	// One use left: at least 1.
	one := *tab
	one.Mods = slices.Clone(tab.Mods)
	for i, m := range one.Mods {
		if strings.Contains(m.Text, "uses remaining") {
			one.Mods[i].Text = strings.Replace(m.Text, "17 uses", "1 uses", 1)
			one.Mods[i].Values = []float64{1}
		}
	}
	if got := usesMin(BuildQuery(&one, ix, game).Ladder.Loose().Search.Query); got != 1 {
		t.Errorf("one use, loose: uses ≥ %v, want 1", got)
	}
	// A unique tablet's search carries its uses too (at StatMinFactor). No unique tablet has
	// sockets, so it has no search with one socket fewer.
	for _, u := range []struct {
		name string
		uses int
		item *parser.Item
	}{
		{"Freedom of Faith", 5, fixtureItem(t, filepath.Join("..", "..", "..", "parser", "testdata", "clipboard", "thirdparty", "sidekick_Freedom_of_Faith_e8d13279"))},
		{"Mastered Domain", 1, fixtureItem(t, "unique_tablet_mastered_domain")},
	} {
		if !u.item.IsUnique() || TabletUses(u.item) != u.uses {
			t.Fatalf("%s: unique %v, %d uses", u.name, u.item.IsUnique(), TabletUses(u.item))
		}
		q := BuildQuery(u.item, ix, game).Search.Query
		if got, want := usesMin(q), math.Ceil(float64(u.uses)*StatMinFactor-1e-9); got != want || q.Name != u.name {
			t.Errorf("%s: name %q, uses ≥ %v, want %v", u.name, q.Name, got, want)
		}
	}
	// Not a tablet: no uses filter, the ladder without a base type.
	suit := BuildQuery(fixtureItem(t, "chest_victory_suit_2s"), ix, game)
	if usesMin(suit.Search.Query) != 0 || suit.Ladder.Near().Search.Query.Type != "" {
		t.Error("body armour: uses filter or base type on the ladder")
	}
}

// A weak fractured line that only feeds a pseudo total does not make the total fractured: no
// search of the plan asks for fractured items (the synthetic amulet: explicit T1 fire
// resistance, fractured T8 cold resistance). The same line at a strong tier does.
func TestWeakFracturedPartNoFilter(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	item := fixtureItem(t, "amulet_weak_fractured_res")
	p := BuildQuery(item, ix, game)
	if asksFractured(p.Search) {
		t.Error("exact search asks for fractured items")
	}
	if p.Ladder == nil {
		t.Fatal("no ladder")
	}
	for _, fs := range ladderSearches(p.Ladder) {
		if asksFractured(fs.Search) {
			t.Errorf("%s search (kept %q) asks for fractured items", fs.Kind, fs.Kept)
		}
	}
	strong := *item
	strong.Mods = slices.Clone(item.Mods)
	for i, m := range strong.Mods {
		if m.Type == parser.ModFractured {
			strong.Mods[i].Tier = 1
		}
	}
	ps := BuildQuery(&strong, ix, game)
	if near := ps.Ladder.Near(); near == nil || !asksFractured(near.Search) {
		t.Error("a T1 fractured resistance in the total: near does not ask for fractured items")
	}
}

// A fractured mod merged into a stat an earlier mod of the item already made (two mods of one
// stat, the second fractured) makes the stat fractured: the exact search keeps one Life filter
// (the sum) and asks for fractured items, and so does every ladder search that keeps it.
func TestFracturedMergedIntoStat(t *testing.T) {
	E, F := parser.ModExplicit, parser.ModFractured
	matcher := fakeMatcher{
		"explicit|+60 to maximum Life":  mt("explicit", "stat_3299347043", 60),
		"fractured|+50 to maximum Life": mt("explicit", "stat_3299347043", 50), // the index maps a fractured line to its explicit twin
		"explicit|+40 to Intelligence":  mt("explicit", "stat_328541901", 40),
	}
	item := &parser.Item{
		Advanced: true, Class: "Body Armours", Rarity: parser.RarityRare, BaseType: "Sacrificial Regalia", ItemLevel: 81, FracturedItem: true,
		Properties: map[string]float64{"Energy Shield": 349},
		Mods: []parser.Mod{
			tiered(E, parser.AffixPrefix, "Virile", 2, "+60 to maximum Life"),
			tiered(E, parser.AffixSuffix, "of the Prodigy", 2, "+40 to Intelligence"),
			tiered(F, parser.AffixPrefix, "Hale", 3, "+50 to maximum Life"),
		},
	}
	p := BuildQuery(item, matcher, fakeGame{})
	if !asksFractured(p.Search) {
		t.Error("exact search does not ask for fractured items")
	}
	if got := strings.Count(queryJSON(t, p.Search.Query), "stat_3299347043"); got != 1 {
		t.Errorf("exact search has %d Life filters, want 1 (merged)", got)
	}
	for _, fs := range ladderSearches(p.Ladder) {
		keepsLife := slices.ContainsFunc(fs.Kept, func(k string) bool { return strings.Contains(k, "Life") })
		if asksFractured(fs.Search) != keepsLife {
			t.Errorf("%s search (kept %q): fractured_item %v", fs.Kind, fs.Kept, asksFractured(fs.Search))
		}
	}
}
