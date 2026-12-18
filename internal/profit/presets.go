package profit

import (
	"reflect"
	"slices"
)

// Each preset owns its recipe and targets. Only the player's common
// spending limits and safety choices can tighten its constraints.
func AllPresets(shared Filters, saved []Strategy) []Strategy {
	var list []Strategy
	for _, c := range shared.Searches() {
		if len(c.Totals) == 0 {
			c.Totals = nil
		}
		if c.Class == "" || reflect.DeepEqual(c, Criteria{Class: AllTypes}) {
			continue
		}
		f := shared
		f.Criteria, f.Others = c, nil
		list = append(list, Strategy{"Shortlist · " + c.Label(), f})
	}
	add := func(s Strategy, custom bool) {
		f := &s.Filters
		f.limitSpend(shared)
		if custom {
			f.MinProfit = max(f.MinProfit, shared.MinProfit)
			f.MinROI = max(f.MinROI, shared.MinROI)
		} else {
			f.MinProfit, f.MinROI = shared.MinProfit, shared.MinROI
		}
		f.HighOnly = f.HighOnly || shared.HighOnly
		f.MinChance = max(f.MinChance, shared.MinChance)
		f.Quality = f.Quality && shared.Quality
		f.Sockets = f.Sockets && shared.Sockets
		f.Runes = f.Runes && shared.Runes
		f.Slams = f.Slams && shared.Slams
		list = append(list, s)
	}
	for _, s := range saved {
		add(s, true)
	}
	ideas := Ideas()
	// Prioritize single-rune finishes for high returns on a small outlay.
	// Otherwise narrow finish searches get the first comparison requests.
	priority := func(f Filters) int {
		if shared.MinROI >= 1 && shared.Runes && len(f.Sequence) == 1 && f.Totals["Empty sockets"] > 0 {
			return 1
		}
		return 0
	}
	slices.SortStableFunc(ideas, func(a, b Strategy) int {
		if d := priority(b.Filters) - priority(a.Filters); d != 0 {
			return d
		}
		return len(b.Filters.Finish) - len(a.Filters.Finish)
	})
	for _, s := range ideas {
		add(s, false)
	}
	return list
}

type PresetResult struct {
	Strategy
	Coverage                                            Coverage
	Checked, Picks, Leads, Below, NeedStart, NeedFinish int
}

func (r Report) FiltersFor(o Offer, fallback Filters) Filters {
	if o.Preset >= 0 && o.Preset < len(r.Presets) {
		return r.Presets[o.Preset].Filters
	}
	return fallback
}

func (r *PresetResult) record(matches []Choice) {
	r.Checked++
	if len(matches) == 0 {
		r.Below++
		return
	}
	c := matches[0]
	switch {
	case c.Group == Recommended:
		r.Picks++
	case c.Group == Lead:
		r.Leads++
	case c.Group == Missing && !c.Before.Supported:
		r.NeedStart++
	case c.Group == Missing:
		r.NeedFinish++
	}
}

func prefer(a, b Choice) bool {
	if groupRank(a.Group) != groupRank(b.Group) {
		return groupRank(a.Group) < groupRank(b.Group)
	}
	if a.Group == Missing && a.Before.Near != b.Before.Near {
		return a.Before.Near > b.Before.Near
	}
	return better(a.Quote, b.Quote)
}

// PrioritizeUnseen gives the next user-requested scan to presets that
// missed live data, without scheduling any work during a cooldown.
func (r Report) PrioritizeUnseen(list []Strategy) {
	unread := map[string]bool{}
	for _, p := range r.Presets {
		if p.Coverage.Problem != "" && p.Coverage.Fetched == 0 {
			unread[p.Name] = true
		}
	}
	slices.SortStableFunc(list, func(a, b Strategy) int {
		if unread[a.Name] == unread[b.Name] {
			return 0
		}
		if unread[a.Name] {
			return -1
		}
		return 1
	})
}

// A zero ceiling means unrestricted. Recheck at evaluation time as the
// caller can lower a budget between gathering the offers and pricing them.
func (f *Filters) limitSpend(shared Filters) {
	if cap := shared.purchaseCap(); cap > 0 && (f.purchaseCap() == 0 || cap < f.purchaseCap()) {
		f.tradeCap = shared.tradeCap
	}
	limit := func(a, b float64) float64 {
		if a <= 0 || b > 0 && b < a {
			return b
		}
		return a
	}
	f.Budget = limit(f.Budget, shared.Budget)
	f.MaxBuy = limit(f.MaxBuy, shared.MaxBuy)
	f.MaxCraft = limit(f.MaxCraft, shared.MaxCraft)
}
