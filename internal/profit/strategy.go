package profit

import (
	"cmp"
	"context"
	"fmt"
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
		prep("High ES helmets", "Helmets", price.ItemTotals{"Energy Shield": 200}),
		prep("Hybrid evasion and ES", "Body Armours", price.ItemTotals{"Energy Shield": 300, "Evasion Rating": 900}),
		prep("Physical bows", "Bows", price.ItemTotals{price.PropPhysicalDPS: 350}),
		prep("Physical two-handed maces", "Two Hand Maces", price.ItemTotals{price.PropPhysicalDPS: 450}),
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

// Capture the recipe and a reusable search around the observed property
// band. A later scan must establish the actual price of each new candidate.
func FromChoice(c Choice, f Filters) Strategy {
	s := c.Offer.Listing.Item
	if s == nil {
		return Strategy{}
	}
	f.Others = nil
	if c.Offer.Item == nil {
		f.Criteria = resaleCriteria(s)
		f.Sequence = nil
		f.Quality, f.Sockets, f.Runes, f.Slams = false, false, false, false
		return Strategy{f.Label(), f}
	}
	f.Criteria = Criteria{Class: s.Class, Base: s.BaseType, Rarity: s.Rarity, NoQuality: s.Quality == 0,
		Unaugmented: s.Sockets == 0 || s.SocketContentsKnown && s.OccupiedSockets == 0}
	if a := price.Capacity(s); a.Known {
		f.ModCount = a.Used
	}
	f.Slams = c.Paths() > 1
	f.Sequence = RecipeNames(c)
	stats := price.Totals(s, false)
	for _, key := range []string{price.PropPhysicalDPS, "Energy Shield", "Evasion Rating", "Armour"} {
		if v := stats[key]; v >= 50 {
			if f.Totals == nil {
				f.Totals = price.ItemTotals{}
			}
			f.Totals[key] = math.Floor(v/50) * 50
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
		st := FromChoice(c, f)
		key := fmt.Sprintf("%s/%s/%s/%d/%v/%t/%t/%s", st.Filters.Class, st.Filters.Base, st.Filters.Rarity, st.Filters.ModCount, st.Filters.Totals, st.Filters.NoQuality, st.Filters.Unaugmented, c.Action())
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

// ResearchFinishes enumerates legal before/after search examples even when
// no finished items have been observed. It does not recommend buying them.
func ResearchFinishes(o Offer, f Filters) []Finish {
	if o.Item == nil || o.Listing.Item == nil {
		return nil
	}
	cap := price.Capacity(o.Listing.Item)
	if !cap.Known || cap.Blocked != "" {
		return nil
	}
	var list []Finish
	for _, a := range stages(context.Background(), o.Item, cap, f, func(context.Context, string) (float64, bool) { return 0, false }) {
		if len(a.steps) == 0 {
			continue
		}
		label := fmt.Sprintf("%d%% quality · %d sockets", a.item.Quality, a.item.RuneSockets)
		var runes []string
		for _, s := range a.steps {
			if strings.HasSuffix(s.Material, " Rune") {
				runes = append(runes, s.Material)
			}
		}
		if len(runes) > 0 {
			label += " · " + strings.Join(runes, " + ")
		}
		list = append(list, Finish{label, a.item})
	}
	return list
}

type Finish struct {
	Label string
	Item  *parser.Item
}
