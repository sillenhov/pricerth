package price

import (
	"context"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/trade"
)

// ---- minor stats on the ladder (spec section 3) ----

// The core keeps min(2, non-minor stats): with a property total that may be
// none (the keys and the totals alone); without one, at least one stat.
func TestCoreSizeMinor(t *testing.T) {
	minor := func(u float64) trade.LadderStat { return trade.LadderStat{Units: u, Minor: true} }
	major := func(u float64) trade.LadderStat { return trade.LadderStat{Units: u} }
	for _, c := range []struct {
		name   string
		stats  []trade.LadderStat
		totals bool
		want   int
	}{
		{"two minor, a total", []trade.LadderStat{minor(0.5), minor(0.42)}, true, 0},
		{"two minor, no total", []trade.LadderStat{minor(0.5), minor(0.42)}, false, 1},
		{"one normal, two minor, a total", []trade.LadderStat{major(1), minor(0.5), minor(0.42)}, true, 1},
		{"three normal and a minor, a total", []trade.LadderStat{major(1), major(0.85), major(0.7), minor(0.5)}, true, 2},
		{"three normal and a minor, no total", []trade.LadderStat{major(1), major(0.85), major(0.7), minor(0.5)}, false, 2},
		{"none", nil, true, 0},
		{"none, no total", nil, false, 0},
	} {
		if got := coreSize(c.stats, c.totals); got != c.want {
			t.Errorf("%s: core size %d, want %d", c.name, got, c.want)
		}
	}
}

// The searches one stat short (spec section 3): first without every minor stat at once, then
// also without the remaining stat with the fewest units; each only while it keeps more stats
// than the core. An item without minor stats is searched as before: without the stat with the
// fewest units, then the two.
func TestShortDrops(t *testing.T) {
	major := func(u float64) trade.LadderStat { return trade.LadderStat{Units: u} }
	minor := func(u float64) trade.LadderStat { return trade.LadderStat{Units: u, Minor: true} }
	ring := []trade.LadderStat{major(2.55), major(1), major(0.85), major(1.7)}
	six := []trade.LadderStat{major(1), major(0.85), major(0.7), major(0.6), minor(0.5), minor(0.42)}
	five := six[:3:3]
	five = append(five, minor(0.5), minor(0.42))
	for _, c := range []struct {
		name  string
		stats []trade.LadderStat
		want  [][]int
	}{
		{"no minor stat", ring, [][]int{{2}}},
		{"five, no minor stat", append(slices.Clone(ring), major(0.5)), [][]int{{4}, {4, 2}}},
		{"four normal, two minor", six, [][]int{{4, 5}, {4, 5, 3}}},
		{"three normal, two minor: the second would be the core", five, [][]int{{3, 4}}},
		{"a minor stat worth more than a normal one still goes first", []trade.LadderStat{major(1), major(0.85), major(0.3), major(0.2), minor(0.5)}, [][]int{{4}, {4, 3}}},
		{"minor stats only: no short search (dropping them all leaves the core's)", []trade.LadderStat{minor(0.5), minor(0.42)}, nil},
		{"two normal, two minor: without the minor ones is the core", []trade.LadderStat{major(1), major(0.85), minor(0.5), minor(0.42)}, nil},
	} {
		if got := shortDrops(c.stats); !slices.EqualFunc(got, c.want, slices.Equal[[]int]) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The tried line, note and warning name every minor stat as "minor stats" when a search drops
// them all and they are two or more, after the other stats it drops, joined by "and"; one minor
// stat dropped is named.
func TestLadderWordsMinorStats(t *testing.T) {
	drop := func(kept, dropped, minor []string) *trade.FallbackSearch {
		return &trade.FallbackSearch{Kind: trade.FallbackDrop, Kept: kept, Dropped: dropped, DroppedMinor: minor}
	}
	m := []string{"+44 to Accuracy Rating", "Leeches 7.58% of Physical Damage as Mana"}
	for _, c := range []struct {
		fs                 *trade.FallbackSearch
		what, note, caveat string
	}{
		{drop([]string{"A", "B", "C"}, m, m), "without minor stats", "closest listings lack minor stats",
			"no listing has all your stats: priced from ones without minor stats — treat it as a floor"},
		{drop([]string{"A", "B"}, append([]string{"C"}, m...), m), "without C and minor stats", "closest listings lack C and minor stats",
			"no listing has all your stats: priced from ones without C and minor stats — treat it as a floor"},
		{drop([]string{"A", "B"}, []string{"17.9 Life Regeneration per second"}, []string{"17.9 Life Regeneration per second"}),
			"without 17.9 Life Regeneration per second", "closest listings lack 17.9 Life Regeneration per second",
			"no listing has all your stats: priced from ones without 17.9 Life Regeneration per second — treat it as a floor"},
		{drop([]string{"A", "B"}, []string{"C", "17.9 Life Regeneration per second"}, []string{"17.9 Life Regeneration per second"}),
			"without C and 17.9 Life Regeneration per second", "closest listings lack C and 17.9 Life Regeneration per second",
			"no listing has all your stats: priced from ones without C and 17.9 Life Regeneration per second — treat it as a floor"}, // "and" before the last
		{drop([]string{"A"}, []string{"B", "C", "D", "E", "F"}, []string{"E", "F"}), "only A",
			"closest listings lack B, C, D and minor stats", "no listing has all your stats: priced from ones without B, C, D and minor stats — treat it as a floor"},
		{drop(nil, m, m), "without minor stats", "closest listings lack minor stats",
			"no listing has all your stats: priced from ones without minor stats — treat it as a floor"},
		{drop([]string{"A"}, []string{"B", "C"}, nil), "only A", "closest listings lack B and C",
			"no listing has all your stats: priced from ones without B and C — treat it as a floor"},
	} {
		if got := ladderWhat(c.fs); got != c.what {
			t.Errorf("%v: what %q, want %q", c.fs.Dropped, got, c.what)
		}
		if got := kindNote(c.fs); got != c.note {
			t.Errorf("%v: note %q, want %q", c.fs.Dropped, got, c.note)
		}
		if got := kindWarning(c.fs); got != c.caveat {
			t.Errorf("%v: warning %q, want %q", c.fs.Dropped, got, c.caveat)
		}
	}
}

// The searches of the helmet "dmg:1 spell:2 cast:3 acc:1 lph:1" (units 1,
// 0.85, 0.7, 0.5, 0.5; the last two minor) with 100 Energy Shield (120 at
// 20 % quality): a defence total.
const (
	minorExact = "T dmg:90 spell:27 cast:14 acc:90 lph:5 es:108"
	minorNear  = "dmg:80 spell:24 cast:12 acc:80 lph:4 es:96"
	minorShort = "dmg:80 spell:24 cast:12 es:96" // without both minor stats at once
	minorCore  = "dmg:90 spell:27 es:108"
)

// On a helmet with a defence total, the search one stat short drops both minor stats at once
// ("without minor stats"); the next one would keep only the core's stats, so the core follows.
// Its listings have the helmet's Energy Shield (without it they lack too much for the pool's
// support, A1, and the climb would go on).
func TestRunShortDropsMinorStats(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "acc:1", "lph:1")
	item.Properties = map[string]float64{"Energy Shield": 100}
	shortItem := ladderListed("dmg", "spell", "cast")
	shortItem["properties"] = []any{map[string]any{"name": "[EnergyShield|Energy Shield]", "values": []any{[]any{"100", 1}}}}
	ls := newLadderSetup(t, map[string]searchAnswer{minorShort: listed(6, div(5), shortItem)})
	_, s, _ := ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q, []string{minorExact, minorNear, minorShort}) {
		t.Fatalf("searches = %q", q)
	}
	if want := []string{"exact: 0 listings", "near: 0 listings", "without minor stats: 6 listings"}; !slices.Equal(s.Tried, want) {
		t.Errorf("tried = %q, want %q", s.Tried, want)
	}
	ls = newLadderSetup(t, map[string]searchAnswer{minorCore: n(20, div(2))})
	ls.run(t, context.Background(), item, m)
	if q := ls.queries(); !slices.Equal(q[:4], []string{minorExact, minorNear, minorShort, minorCore}) {
		t.Errorf("searches = %q", q)
	}
}

// A helmet of minor stats only with a defence total: no search one stat
// short; the core is the total alone, the loose search too at 80 %; with
// the core priced, tightening adds the minor stats back.
func TestRunMinorOnlyCoreIsTheTotal(t *testing.T) {
	item, m := ladderHelmet(t, "acc:1", "lph:1")
	item.Properties = map[string]float64{"Energy Shield": 100}
	ls := newLadderSetup(t, nil)
	ls.run(t, context.Background(), item, m)
	want := []string{"T acc:90 lph:5 es:108", "acc:80 lph:4 es:96", "es:108", "es:96"}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("nothing found: searches = %q, want %q", q, want)
	}
	ls = newLadderSetup(t, map[string]searchAnswer{"es:108": n(20, div(2)), "acc:90 es:108": n(12, div(3))})
	_, s, _ := ls.run(t, context.Background(), item, m)
	want = []string{"T acc:90 lph:5 es:108", "acc:80 lph:4 es:96", "es:108", "acc:90 es:108"}
	if q := ls.queries(); !slices.Equal(q, want) {
		t.Errorf("core priced: searches = %q, want %q", q, want)
	}
	if len(s.Tried) < 4 || !strings.HasPrefix(s.Tried[2], "without minor stats: 20 listings") || !strings.HasPrefix(s.Tried[3], "without Grants 5 Life per Enemy Hit: 12 listings") {
		t.Errorf("tried = %q", s.Tried)
	}
}

// PlannedLadder lists the climb's searches in order: near, near at 90 %, the searches one stat
// short, the core, loose and the first tightening search, built by the climb's own rules
// (shortDrops, coreSize).
func TestPlannedLadder(t *testing.T) {
	item, m := ladderHelmet(t, "dmg:1", "spell:2", "cast:3", "acc:1", "lph:1")
	item.Properties = map[string]float64{"Energy Shield": 100}
	l := trade.BuildQueryWith(item, m, fakeLookup{}, nil).Ladder
	var got []string
	for _, s := range PlannedLadder(l) {
		got = append(got, s.Step+" "+s.What+" "+ladderKey(s.Search.Search.Query))
	}
	want := []string{
		"near near " + minorNear,
		"near at 90 % any base dmg:90 spell:27 cast:14 acc:90 lph:5 es:108",
		"short 1 without minor stats " + minorShort,
		"core without " + ladderMods["cast"].text + " and minor stats " + minorCore,
		"loose weaker rolls dmg:80 es:96",
		"tighten 1 without minor stats dmg:90 spell:27 cast:14 es:108",
	}
	if !slices.Equal(got, want) {
		t.Errorf("planned:\n%q\nwant\n%q", got, want)
	}
}
