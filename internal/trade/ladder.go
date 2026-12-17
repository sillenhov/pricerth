package trade

import (
	"encoding/json"
	"slices"

	"pricerth/internal/parser"
)

// The fallback ladder (spec docs/superpowers/specs/2026-12-15-hard-stat-fallback-design.md,
// section 2): the searches that give up as little of the exact search as
// possible when it finds too few listings. Every search requires all of its
// stats: none is ever demoted to "1 of N". The ladder describes the searches;
// the price package decides which run (spec section 3).

// LadderStat is one non-key stat of the ladder.
type LadderStat struct {
	Label    string // see statCandidate.label
	Valuable bool   // a valuable mod (a pseudo total: one of its parts is)
	Tier     int    // best tier of its mods (the game's, as ordered); 0 = unknown
	Minor    bool   // a minor mod (a pseudo total: every one of its parts is)
	// Units are the value units (estimator spec 8.2: role weight × tier
	// factor) summed over the mods the stat totals; the searches one stat
	// short drop the stats with the fewest (spec section 3, step 3).
	Units float64
}

// FallbackKind says how a fallback search differs from the exact search.
type FallbackKind string

const (
	FallbackNear  FallbackKind = "near"  // every stat at NearStatMinFactor, DPS at WeaponDPSFactor; any base; nothing dropped
	FallbackDrop  FallbackKind = "drop"  // stats dropped (see FallbackSearch.Dropped); any base
	FallbackBase  FallbackKind = "base"  // every stat of the totals selection, any base
	FallbackLoose FallbackKind = "loose" // keys + the first stat (not a minor one with a total), rolls and defences at RelaxedStatMinFactor, DPS at WeaponLooseDPSFactor; any base
	// FallbackSockets: a unique's search with one socket fewer than its own, or a corrupted
	// gem's with one support socket fewer (Plan.FewerSockets).
	FallbackSockets FallbackKind = "sockets"
	// FallbackGemLevel: a corrupted gem's search from its level up, its sockets kept
	// (Plan.HigherLevel).
	FallbackGemLevel FallbackKind = "gem_level"
)

// NearStatMinFactor is the share of each non-key value (and of the defence
// totals) the near search and the searches one stat short ask for (spec
// section 3, revision 4); key mods stay at StatMinFactor.
const NearStatMinFactor = 0.8

// A weapon's price follows about the tenth power of its DPS (spec 9.9), so
// its searches ask for DPS closer to the item's than for its other values:
// the share of its DPS, and of its physical or elemental DPS (spec 7.2),
// each search asks for. Attacks per second keeps the bound of the search's
// own factor (spec 7.2b).
const (
	// WeaponDPSFactor: every search but the loose one (the exact search, near, the searches one
	// stat short, core and tightening).
	WeaponDPSFactor = 0.95
	// WeaponLooseDPSFactor: the loose search (near too, as WeaponNearDPSFactor).
	WeaponLooseDPSFactor = 0.90
)

// FallbackSearch is one search of the ladder. Kept and Dropped are the labels
// of the ladder's stats (Ladder.Stats) the search requires and does not
// require, in priority order.
//
// DroppedMinor are the labels of the ladder's minor stats when the search
// drops every one of them (and there is one), else nil: the player reads
// them as "minor stats" when they are two or more, one by its label (spec
// section 3, rounds 10 and 11).
type FallbackSearch struct {
	Search        *SearchRequest
	Kind          FallbackKind
	Kept, Dropped []string
	DroppedMinor  []string `json:",omitempty"`
	// Sockets is the item's socket count of a FallbackSockets search.
	Sockets int `json:",omitempty"`
	// Level is the gem's level of a FallbackGemLevel search.
	Level int `json:",omitempty"`
}

// Ladder describes the fallback searches of one plan. It is built from the totals selection
// (pseudo totals replacing their parts): K = the key filters, Stats = the other filters in
// priority order. No search has a base type or an item level filter (spec 7.5); the other
// filters (category, state filters, defence and DPS totals) are the exact search's, and key
// filters always ask for StatMinFactor. fractured_item is per search: only while it keeps a key
// or stat a fractured modifier feeds (spec section 2). A nil *Ladder describes no search.
type Ladder struct {
	tuning SearchTuning
	item   *parser.Item
	base   Query            // the totals query without base type, item level and stats
	keys   []*statCandidate // K
	stats  []*statCandidate // the other stats, priority order
	local  localTotals      // the equipment totals of the searches
	// fracturable: a fractured magic or rare item (fractured_item per search)
	fracturable bool
}

// newLadder is the ladder of item; totals is its totals search, whose stat
// filters came from sel.
func newLadder(totals *SearchRequest, item *parser.Item, sel statSelection) *Ladder {
	l := &Ladder{item: item, keys: sel.keys, stats: sel.and, local: sel.totals, fracturable: fracturable(item)}
	l.base = totals.Query.clone()
	if !IsTablet(item.Class) {
		l.base.Type = "" // a tablet keeps its type on every search
	}
	l.base.Stats = nil
	if g := l.base.Filters[GroupType]; g != nil {
		delete(g.Filters, "ilvl")
	}
	if g := l.base.Filters[GroupMisc]; g != nil {
		delete(g.Filters, "fractured_item") // per search (search)
	}
	return l
}

// HasTotals reports whether the ladder's searches carry a property total: an armour piece's
// defences or a weapon's DPS (spec 7.2). The core and the loose search then never keep a minor
// stat (spec section 3).
func (l *Ladder) HasTotals() bool {
	return l != nil && (l.local.defence || l.local.damage)
}

// Stats is the non-key stats of the totals selection, in priority order.
func (l *Ladder) Stats() []LadderStat {
	if l == nil {
		return nil
	}
	var out []LadderStat
	for _, c := range l.stats {
		out = append(out, LadderStat{Label: c.label(), Valuable: c.valuable, Tier: c.tier, Minor: c.minor, Units: c.units})
	}
	return out
}

// Near is the search requiring the keys and every stat, the non-key values and the defence
// totals at NearStatMinFactor and the DPS totals at WeaponDPSFactor, on any base and item level
// (spec section 3, step 2); nil when it would have no stat and no defence or DPS filter.
func (l *Ladder) Near() *FallbackSearch {
	if l == nil {
		return nil
	}
	return l.search(FallbackNear, l.stats, NearStatMinFactor, WeaponDPSFactor)
}

// NearWithout is Near without the stats drop (indices into Stats; order,
// repeats and out-of-range indices do not matter), its DPS totals at
// WeaponDPSFactor: kind drop (Near when nothing is dropped); nil when it
// would have no stat and no defence or DPS filter.
func (l *Ladder) NearWithout(drop []int) *FallbackSearch {
	if l == nil {
		return nil
	}
	var kept []*statCandidate
	for i, c := range l.stats {
		if !slices.Contains(drop, i) {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(l.stats) {
		return l.Near()
	}
	return l.search(FallbackDrop, kept, NearStatMinFactor, WeaponDPSFactor)
}

// Subset is the search requiring the keys and the stats keep (indices into
// Stats; order, repeats and out-of-range indices do not matter), on any base
// and item level: kind base when it keeps every stat, else drop. nil when it
// would have no stat and no defence or DPS filter.
func (l *Ladder) Subset(keep []int) *FallbackSearch {
	if l == nil {
		return nil
	}
	var kept []*statCandidate
	for i, c := range l.stats {
		if slices.Contains(keep, i) {
			kept = append(kept, c)
		}
	}
	kind := FallbackDrop
	if len(kept) == len(l.stats) {
		kind = FallbackBase
	}
	return l.search(kind, kept, StatMinFactor, WeaponDPSFactor)
}

// Loose is the search requiring the keys and the first stat, every non-key value and the defence
// totals at RelaxedStatMinFactor and the DPS totals at WeaponLooseDPSFactor, on any base and
// item level; nil when it would have no stat and no defence or DPS filter. The minor rule: when
// the searches carry a property total (HasTotals) and the first stat is minor, Loose keeps no
// stat (the keys and the totals alone).
func (l *Ladder) Loose() *FallbackSearch {
	if l == nil {
		return nil
	}
	kept := l.stats[:min(len(l.stats), 1)]
	if len(kept) > 0 && kept[0].minor && l.HasTotals() {
		kept = nil
	}
	return l.search(FallbackLoose, kept, RelaxedStatMinFactor, WeaponLooseDPSFactor)
}

// search is the search of kind requiring the keys and kept, with every non-key value and the
// defence totals at factor and the DPS totals at dpsFactor (attacks per second at factor's
// bound); nil without a stat, defence or DPS filter. At StatMinFactor the defence totals are the
// totals search's; the DPS totals are always at dpsFactor (at StatMinFactor and WeaponDPSFactor
// the totals search's). It asks for fractured items only while a key or a kept stat is fed by a
// fractured modifier.
func (l *Ladder) search(kind FallbackKind, kept []*statCandidate, factor, dpsFactor float64) *FallbackSearch {
	req := newSearchRequest()
	req.Query = l.base.clone() // the exact search's status: securable
	req.Query.Stats = statGroupsOf(l.keys, kept, factor)
	usesFilter(&req.Query, l.item, factor)
	if factor != StatMinFactor && l.local.defence {
		defenceFilters(&req.Query, l.item, factor)
	}
	if l.local.damage {
		dpsFilters(&req.Query, l.item, dpsFactor, factor)
	}
	l.tuning.applyMinima(&req.Query)
	if !hasValueFilters(&req.Query) {
		return nil
	}
	if l.fracturable && anyFractured(l.keys, kept) {
		req.Query.SetFilter(GroupMisc, "fractured_item", BoolFilter(true))
	}
	var dropped, minor []*statCandidate
	keptMinor := false
	for _, c := range l.stats {
		switch {
		case !slices.Contains(kept, c):
			dropped = append(dropped, c)
			if c.minor {
				minor = append(minor, c)
			}
		case c.minor:
			keptMinor = true
		}
	}
	if keptMinor {
		minor = nil
	}
	return &FallbackSearch{Search: req, Kind: kind, Kept: l.labels(kept), Dropped: l.labels(dropped), DroppedMinor: l.labels(minor)}
}

// labels are the labels of cs (nil for none).
func (l *Ladder) labels(cs []*statCandidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.label())
	}
	return out
}

// QueryKey identifies a query: two queries with the same key are the same
// search (encoding/json sorts map keys).
func QueryKey(q Query) string { return queryKey(q) }

// queryKey identifies a query: two queries with the same key are the same
// search (encoding/json sorts map keys).
func queryKey(q Query) string {
	b, _ := json.Marshal(q)
	return string(b)
}

// clone is a copy of q that shares no slice, map or pointer with it that a
// caller may modify.
func (q Query) clone() Query {
	c := q
	if q.Status != nil {
		c.Status = &Option{Option: q.Status.Option}
	}
	c.Stats = slices.Clone(q.Stats)
	for i, g := range c.Stats {
		c.Stats[i].Filters = slices.Clone(g.Filters)
	}
	if q.Filters != nil {
		c.Filters = make(map[string]*FilterGroup, len(q.Filters))
		for id, g := range q.Filters {
			ng := &FilterGroup{Disabled: g.Disabled, Filters: make(map[string]Filter, len(g.Filters))}
			for fid, f := range g.Filters {
				ng.Filters[fid] = f
			}
			c.Filters[id] = ng
		}
	}
	return c
}

// Narrower reports whether every listing matching y also matches x, as far
// as their requests tell (spec section 3, "Budget and the deep path"): both
// search any base (no type, name or term) with the same status, and y asks
// at least as much as x of every filter x has — every stat x requires, at the
// same or a higher minimum (the same or a lower maximum, the same option),
// and every other filter of x with an equal option and an equal or tighter
// range. A filter only y has makes it narrower still. Groups other than
// "and" groups are not judged: false.
func Narrower(y, x *SearchRequest) bool {
	if y == nil || x == nil {
		return false
	}
	qy, qx := y.Query, x.Query
	switch {
	case qx.Type != "" || qx.Name != "" || qx.Term != "" || qy.Type != "" || qy.Name != "" || qy.Term != "":
		return false
	case (qx.Status == nil) != (qy.Status == nil), qx.Status != nil && qx.Status.Option != qy.Status.Option:
		return false
	}
	ys, ok := andStats(qy.Stats)
	if !ok {
		return false
	}
	xs, ok := andStats(qx.Stats)
	if !ok {
		return false
	}
	for id, fx := range xs {
		fy, has := ys[id]
		if !has || !statWithin(fy, fx) {
			return false
		}
	}
	for gid, gx := range qx.Filters {
		if gx == nil || gx.Disabled {
			continue
		}
		gy := qy.Filters[gid]
		if gy == nil || gy.Disabled {
			return false
		}
		for id, fx := range gx.Filters {
			fy, has := gy.Filters[id]
			if !has || fy.Option != fx.Option || !rangeWithin(fy.Min, fy.Max, fx.Min, fx.Max) {
				return false
			}
		}
	}
	return true
}

// andStats are the enabled stat filters of "and" groups by id; false when a
// group of another kind (or bounded, or a repeated id) is enabled.
func andStats(gs []StatGroup) (map[string]*StatValue, bool) {
	out := map[string]*StatValue{}
	for _, g := range gs {
		if g.Disabled {
			continue
		}
		if g.Type != "and" || g.Value != nil {
			return nil, false
		}
		for _, f := range g.Filters {
			if f.Disabled {
				continue
			}
			if _, dup := out[f.ID]; dup {
				return nil, false
			}
			out[f.ID] = f.Value
		}
	}
	return out, true
}

// statWithin reports whether a stat bounded by y asks at least as much as
// one bounded by x (nil: the stat is merely present).
func statWithin(y, x *StatValue) bool {
	if x == nil {
		return true
	}
	if y == nil {
		return x.Min == nil && x.Max == nil && x.Option == 0
	}
	return y.Option == x.Option && rangeWithin(y.Min, y.Max, x.Min, x.Max)
}

// rangeWithin reports whether [ymin, ymax] lies inside [xmin, xmax] (nil:
// unbounded).
func rangeWithin(ymin, ymax, xmin, xmax *float64) bool {
	if xmin != nil && (ymin == nil || *ymin < *xmin) {
		return false
	}
	if xmax != nil && (ymax == nil || *ymax > *xmax) {
		return false
	}
	return true
}
