package trade

import (
	"slices"
	"strings"
	"testing"
)

// ---- fractured_item only with a fractured stat ----

// asksFractured reports whether req asks for fractured items.
func asksFractured(req *SearchRequest) bool {
	if req == nil {
		return false
	}
	g := req.Query.Filters[GroupMisc]
	return g != nil && g.Filters["fractured_item"].Option == "true"
}

// fracturedCase is a fixture item's plan and which of its ladder stats a
// fractured modifier feeds (by a word of their label); keyFractured: a
// fractured modifier feeds one of its keys.
type fracturedCase struct {
	p            *Plan
	stats        []LadderStat
	fractured    []int // indices into stats
	keyFractured bool
}

func newFracturedCase(t *testing.T, name string, keyFractured bool, fracturedWords ...string) fracturedCase {
	t.Helper()
	item := fixtureItem(t, name)
	if !item.FracturedItem {
		t.Fatalf("%s is not fractured", name)
	}
	p := BuildQuery(item, snapshotIndex(t), snapshotGame(t))
	if p.Ladder == nil {
		t.Fatalf("%s: no ladder", name)
	}
	c := fracturedCase{p: p, stats: p.Ladder.Stats(), keyFractured: keyFractured}
	for _, w := range fracturedWords {
		at := slices.IndexFunc(c.stats, func(s LadderStat) bool { return strings.Contains(s.Label, w) })
		if at < 0 {
			t.Fatalf("%s: no ladder stat %q in %+v", name, w, c.stats)
		}
		c.fractured = append(c.fractured, at)
	}
	return c
}

// indices are the ladder stats whose label has one of words.
func (c fracturedCase) indices(words ...string) []int {
	var out []int
	for i, s := range c.stats {
		for _, w := range words {
			if strings.Contains(s.Label, w) {
				out = append(out, i)
			}
		}
	}
	return out
}

// allBut is every ladder stat but drop.
func (c fracturedCase) allBut(drop []int) []int {
	var out []int
	for i := range c.stats {
		if !slices.Contains(drop, i) {
			out = append(out, i)
		}
	}
	return out
}

// check: the search asks for fractured items exactly when want, and want
// is the rule (a kept stat or a key is fractured).
func (c fracturedCase) check(t *testing.T, what string, fs *FallbackSearch, want bool) {
	t.Helper()
	if fs == nil {
		t.Errorf("%s: no search", what)
		return
	}
	rule := c.keyFractured
	for _, i := range c.fractured {
		rule = rule || slices.Contains(fs.Kept, c.stats[i].Label)
	}
	if rule != want {
		t.Fatalf("%s: the test's want %v is not the rule %v (kept %q)", what, want, rule, fs.Kept)
	}
	if got := asksFractured(fs.Search); got != want {
		t.Errorf("%s (kept %q): fractured_item %v, want %v", what, fs.Kept, got, want)
	}
}

// (a) Bramble Cry: its fractured line ("Adds 41 to 58 Fire Damage") only
// feeds its DPS; no search asks for fractured items.
func TestFracturedDamageLineNoFilter(t *testing.T) {
	c := newFracturedCase(t, "warstaff_bramble_cry", false)
	if asksFractured(c.p.Search) {
		t.Error("exact: fractured_item")
	}
	l := c.p.Ladder
	c.check(t, "near", l.Near(), false)
	c.check(t, "near at 90 %", l.Subset(c.allBut(nil)), false)
	c.check(t, "without minor stats", l.NearWithout(c.allBut(nil)), false)
	c.check(t, "core", l.Subset(nil), false)
	c.check(t, "loose", l.Loose(), false)
}

// (b) The user's sceptre: its fractured modifier is a key ("+3 to Level of
// all Minion Skills"), required by every search: every search asks for
// fractured items.
func TestFracturedKeyEverySearch(t *testing.T) {
	c := newFracturedCase(t, "sceptre_hate_star", true)
	if !asksFractured(c.p.Search) {
		t.Error("exact: no fractured_item")
	}
	l := c.p.Ladder
	c.check(t, "near", l.Near(), true)
	c.check(t, "near at 90 %", l.Subset(c.allBut(nil)), true)
	c.check(t, "without minor stats", l.NearWithout(c.indices("Mana Regeneration")), true)
	c.check(t, "one more short", l.NearWithout(c.indices("Mana Regeneration", "maximum Life")), true)
	c.check(t, "core", l.Subset([]int{0, 1}), true)
	c.check(t, "keys alone", l.Subset(nil), true)
	c.check(t, "loose", l.Loose(), true)
}

// (c) Pandemonium Strike: its fractured modifiers are a trash line ("Gain
// 75 Life per enemy killed", not searched) and a minor leech. The exact and
// near searches keep the leech and ask for fractured items; "without minor
// stats", the core (the DPS market: no stat) and the loose search do not; a
// tightening search that adds the leech back does.
func TestFracturedMinorStat(t *testing.T) {
	c := newFracturedCase(t, "bow_pandemonium_strike", false, "Leeches")
	if !asksFractured(c.p.Search) {
		t.Error("exact: no fractured_item")
	}
	l := c.p.Ladder
	c.check(t, "near", l.Near(), true)
	c.check(t, "near at 90 %", l.Subset(c.allBut(nil)), true)
	c.check(t, "without minor stats", l.NearWithout(c.allBut(nil)), false)
	c.check(t, "core", l.Subset(nil), false)
	c.check(t, "loose", l.Loose(), false)
	c.check(t, "tighten with the leech", l.Subset(c.indices("Leeches")), true)
	c.check(t, "tighten with the other minor", l.Subset(c.indices("Companions")), false)
}

// (d) Hypnotic Collar: its fractured cold resistance feeds the elemental
// resistance total, and its fractured life regeneration is a minor stat.
// The exact search (cold resistance stat for stat) and every search that
// keeps the total or the regeneration ask for fractured items; one that
// keeps neither does not.
func TestFracturedPseudoTotal(t *testing.T) {
	c := newFracturedCase(t, "amulet_hypnotic_collar", false, "total Elemental Resistance", "Life Regeneration")
	if !asksFractured(c.p.Search) {
		t.Error("exact: no fractured_item")
	}
	l := c.p.Ladder
	res, regen := c.indices("total Elemental Resistance"), c.indices("Life Regeneration")
	c.check(t, "near", l.Near(), true)
	c.check(t, "without minor stats", l.NearWithout(regen), true)
	c.check(t, "without the total and the regeneration", l.NearWithout(append(slices.Clone(res), regen...)), false)
	c.check(t, "core (Spirit, life)", l.Subset([]int{0, 1}), false)
	c.check(t, "the total alone", l.Subset(res), true)
	c.check(t, "loose (Spirit)", l.Loose(), false)
}

// (e) Rapture Bane: its fractured modifier is a hybrid of a local line
// ("42% increased Physical Damage", in the DPS) and "+96 to Accuracy
// Rating" (minor): the filter follows the accuracy.
func TestFracturedHybridFollowsSearchedLine(t *testing.T) {
	c := newFracturedCase(t, "bow_rapture_bane", false, "Accuracy")
	if !asksFractured(c.p.Search) {
		t.Error("exact: no fractured_item")
	}
	l := c.p.Ladder
	acc := c.indices("Accuracy")
	c.check(t, "near", l.Near(), true)
	c.check(t, "without the accuracy", l.NearWithout(acc), false)
	c.check(t, "core (crit)", l.Subset([]int{0}), false)
	c.check(t, "crit and accuracy", l.Subset(append([]int{0}, acc...)), true)
	c.check(t, "loose", l.Loose(), false)
}

// (f) An item that is not fractured never asks for it (a fractured unique:
// TestFracturedItemFilter; every plan of the test data before and after:
// the round-11 report).
func TestFracturedNotForPlainItems(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	for _, name := range []string{"warstaff_maelstrom_weaver", "bow_gale_thunder"} {
		item := fixtureItem(t, name)
		p := BuildQuery(item, ix, game)
		for i, fs := range ladderSearches(p.Ladder) {
			if asksFractured(fs.Search) {
				t.Errorf("%s: ladder search %d asks for fractured items", name, i)
			}
		}
		if asksFractured(p.Search) {
			t.Errorf("%s: exact asks for fractured items", name)
		}
	}
}

// Two real fractured items' plans as golden files, each with its ladder: Bramble Cry (its
// fractured line feeds the DPS: no search asks for fractured items) and Hypnotic Collar (its
// fractured cold resistance feeds the searched elemental resistance total, its fractured life
// regeneration is a minor stat: the searches that keep either ask).
func TestFracturedPlanGolden(t *testing.T) {
	ix, game := snapshotIndex(t), snapshotGame(t)
	for _, name := range []string{"warstaff_bramble_cry", "amulet_hypnotic_collar"} {
		t.Run(name, func(t *testing.T) {
			p := BuildQuery(fixtureItem(t, name), ix, game)
			checkGolden(t, name+".json", planJSON(t, p))
			checkGolden(t, name+".ladder.json", ladderJSON(t, p.Ladder))
		})
	}
}
