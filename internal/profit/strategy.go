package profit

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
	"strings"
)

// A strategy holds constraints, never prices, player identities or a listing.
// The same definition is tested again against each new market snapshot.
type Strategy struct {
	Name    string
	Filters Filters
}

type Suggestion struct {
	Strategy
	Sellers int
	Best    float64
	Random  bool
}

type Comparison struct {
	Action               string
	Cost, Resale, Profit float64
}

// Ideas are starting points for research. Only Discover can promote
// a pattern into the current league's evidence-backed suggestions.
func Ideas() []Strategy {
	prep := func(name, class string, stats price.ItemTotals) Strategy {
		f := Default()
		f.Criteria = Criteria{Class: class, Rarity: "Rare", NoQuality: true, Unaugmented: true, Totals: stats}
		f.Slams = false
		return Strategy{name, f}
	}
	roll := func(name string, c Criteria) Strategy {
		f := Default()
		f.Criteria = c
		return Strategy{name, f}
	}
	resale := func(name string, c Criteria) Strategy {
		s := roll(name, c)
		s.Filters.Quality, s.Filters.Sockets, s.Filters.Runes, s.Filters.Slams = false, false, false, false
		return s
	}
	return []Strategy{
		prep("High ES body armour", "Body Armours", price.ItemTotals{"Energy Shield": 400}),
		resistantRobe(),
		highESFinish(),
		oneRuneRobe(),
		prep("High ES helmets", "Helmets", price.ItemTotals{"Energy Shield": 200}),
		prep("Hybrid evasion and ES", "Body Armours", price.ItemTotals{"Energy Shield": 300, "Evasion Rating": 900}),
		prep("Physical bows", "Bows", price.ItemTotals{price.PropPhysicalDPS: 350}),
		prep("Physical two-handed maces", "Two Hand Maces", price.ItemTotals{price.PropPhysicalDPS: 450}),
		physicalCannon(),
		roll("Movement speed boots", Criteria{Class: "Boots", Rarity: "Rare", Totals: price.ItemTotals{"pseudo.pseudo_increased_movement_speed": 30}}),
		roll("Resistance rings", Criteria{Class: "Rings", Rarity: "Rare", Suffixes: 1, Totals: price.ItemTotals{"pseudo.pseudo_total_elemental_resistance": 50}}),
		roll("Caster wands", Criteria{Class: "Wands", Rarity: "Rare", Mod: "level of", Prefixes: 1}),
		roll("Two-mod magic items", Criteria{Class: AllTypes, Rarity: "Magic", ModCount: 2, Tier: 2}),
		roll("One last modifier", Criteria{Class: AllTypes, Rarity: "Rare", ModCount: 5}),
		resale("Named uniques", Criteria{Class: AllTypes, Rarity: "Unique"}),
		resale("Level 20 gems", Criteria{Class: "Gems", Totals: price.ItemTotals{"Gem level": 20}}),
		resale("Currency stacks", Criteria{Class: "Stackable Currency"}),
	}
}

// Damage on an unprepared cannon is measured before the trade site's
// quality normalization. Check the actual projected DPS after both runes.
func physicalCannon() Strategy {
	f := Default()
	f.Criteria = Criteria{Class: "Crossbows", Base: "Trarthan Cannon", Rarity: "Rare", NoQuality: true, Unsocketed: true, Unaugmented: true, Totals: price.ItemTotals{price.PropPhysicalDPS: 530}}
	f.Finish = price.ItemTotals{price.PropPhysicalDPS: 700, "Quality": 20, "Sockets": 2}
	f.Slams = false
	return Strategy{"Trarthan Cannon · 700 physical DPS", f}
}

// Skip quality and socket expenses on starts that only need one rune.
func oneRuneRobe() Strategy {
	f := Default()
	f.Criteria = Criteria{Class: "Body Armours", Base: "Vile Robe", Rarity: "Rare", Totals: price.ItemTotals{"Quality": 20, "Energy Shield": 570, "Sockets": 2, "Empty sockets": 1}}
	f.Finish = price.ItemTotals{"Quality": 20, "Energy Shield": 600, "Sockets": 2}
	f.Sequence = []string{"Greater Iron Rune"}
	f.Quality, f.Sockets, f.Slams = false, false, false
	return Strategy{"Vile Robe · fill one socket", f}
}

// Keep the resistance requirements on both sides of the comparison.
// Lower ES starts supply unchanged prices even if they miss the goal.
func resistantRobe() Strategy {
	f := highESFinish().Filters
	f.Totals = price.ItemTotals{"Energy Shield": 590, "pseudo.pseudo_total_chaos_resistance": 15, "pseudo.pseudo_total_elemental_resistance": 30}
	f.Finish["Energy Shield"] = 850
	return Strategy{"Vile Robe · ES and chaos resistance", f}
}

// This also exercises two empty socket positions and an explicit
// finished target independent of which grades have a market premium.
func highESFinish() Strategy {
	f := Default()
	f.Criteria = Criteria{Class: "Body Armours", Base: "Vile Robe", Rarity: "Rare", NoQuality: true, Unsocketed: true, Unaugmented: true, Totals: price.ItemTotals{"Energy Shield": 400}}
	f.Finish = price.ItemTotals{"Energy Shield": 600, "Quality": 20, "Sockets": 2}
	f.Slams = false
	return Strategy{"Vile Robe · 400 to 600 ES", f}
}

// Capture the recipe and a reusable search around the observed property
// band. A later scan must establish the actual price of each new candidate.
func FromChoice(c Choice, f Filters) Strategy {
	f.tradeCap = price.Amount{}
	s := c.Offer.Listing.Item
	if s == nil {
		return Strategy{}
	}
	if choices := f.Searches(); c.Offer.Search >= 0 && c.Offer.Search < len(choices) {
		f.Criteria = choices[c.Offer.Search]
	}
	f.Totals = maps.Clone(f.Totals)
	f.Others = nil
	if c.Offer.Item == nil {
		f.Criteria = ResaleCriteria(s)
		f.Sequence = nil
		f.Quality, f.Sockets, f.Runes, f.Slams = false, false, false, false
		return Strategy{f.Label(), f}
	}
	f.Class, f.Base, f.Rarity = s.Class, s.BaseType, s.Rarity
	f.NoQuality = s.Quality == 0
	f.Unaugmented = s.Sockets == 0 || s.SocketContentsKnown && s.OccupiedSockets == 0
	if a := price.Capacity(s); a.Known {
		f.ModCount = a.Used
	}
	f.Slams = c.Paths() > 1
	if len(f.Sequence) == 0 {
		f.Sequence = RecipeNames(c)
	}
	stats := price.Totals(s, false)
	for _, key := range []string{price.PropPhysicalDPS, "Energy Shield", "Evasion Rating", "Armour"} {
		if v := stats[key]; v >= 50 {
			if f.Totals == nil {
				f.Totals = price.ItemTotals{}
			}
			f.Totals[key] = max(f.Totals[key], math.Floor(v/50)*50)
		}
	}
	label := s.BaseType
	if len(c.Steps) > 0 {
		label += " · " + c.Steps[0].Name
	}
	return Strategy{label, f}
}

// Discover requires two distinct starting sellers and independently
// supported before/after prices for each. Never infer a sale from a delisting.
func Discover(r Report, f Filters) []Suggestion {
	if r.Partial || r.Skipped > 0 || r.Coverage.Problem != "" {
		return nil
	}
	type group struct {
		s       Suggestion
		sellers map[string]bool
	}
	groups := map[string]*group{}
	for _, c := range r.Results {
		l, q := c.Offer.Listing, c.Quote
		if c.Group != Recommended || l.Item == nil || l.Seller == "" || len(c.Steps) == 0 || !supported(c.Before) || !q.Known || !q.Complete || q.Sellers < 3 || q.Coverage < .9-1e-8 || q.Conservative <= 0 || q.Low <= c.Before.High+q.Cost {
			continue
		}
		st := FromChoice(c, r.FiltersFor(c.Offer, f))
		key := fmt.Sprintf("%#v/%q/%q", st.Filters.Criteria, st.Filters.Sequence, c.Action())
		g := groups[key]
		if g == nil {
			g = &group{s: Suggestion{Strategy: st, Random: c.Paths() > 1}, sellers: map[string]bool{}}
			groups[key] = g
		}
		g.sellers[strings.ToLower(l.Seller)] = true
		g.s.Best = max(g.s.Best, q.Conservative)
	}
	var list []Suggestion
	for _, g := range groups {
		if n := len(g.sellers); n >= 2 {
			g.s.Sellers = n
			list = append(list, g.s)
		}
	}
	slices.SortStableFunc(list, func(a, b Suggestion) int {
		if a.Random != b.Random {
			if a.Random {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.Best, a.Best), cmp.Compare(a.Name, b.Name))
	})
	return list[:min(len(list), 6)]
}

// Finishes shows what a preparation would cost even when there are too
// few current asks to estimate its resale value. It only uses the prices
// observed by this scan, including in an offline preview.
func (s Search) Finishes(c Choice) []Finish {
	o, f := c.Offer, s.Report.FiltersFor(c.Offer, s.filters)
	if o.Item == nil || o.Listing.Item == nil {
		return nil
	}
	cap := price.Capacity(o.Listing.Item)
	if !cap.Known || cap.Blocked != "" {
		return nil
	}
	quote := func(_ context.Context, name string) (float64, bool) { v := s.quotes[name]; return v.Each, v.Known }
	var list []Finish
	for _, a := range stages(context.Background(), o.Item, cap, f, quote) {
		if len(a.steps) == 0 || !reaches(a.item, f.Finish) {
			continue
		}
		cost, known := cost(a.steps)
		paid := cost + o.Listing.Divine
		if known && f.Budget > 0 && paid > f.Budget {
			continue
		}
		finish := Finish{Item: a.item, Label: stepSummary(a.steps), Cost: cost, Known: known}
		if known {
			finish.MinimumAsk = max(paid+f.MinProfit, paid*(1+f.MinROI))
			if supported(c.Before) {
				finish.MinimumAsk = max(finish.MinimumAsk, c.Before.High+cost)
			}
		}
		list = append(list, finish)
	}
	slices.SortStableFunc(list, func(a, b Finish) int {
		if a.Known != b.Known {
			if a.Known {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Cost, b.Cost), cmp.Compare(a.Label, b.Label))
	})
	return list
}

type Finish struct {
	Label            string
	Item             *parser.Item
	Cost, MinimumAsk float64
	Known            bool
}
