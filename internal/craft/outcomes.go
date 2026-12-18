package craft

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math"
	"pricerth/internal/itemstats"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"slices"
	"strings"
)

const ElementalTotal = "Combined elemental resistance"

var OutcomeStats = []string{"Energy Shield", "Evasion Rating", "Armour", ElementalTotal, "Life", "Mana", "Chaos Resistance", price.PropTotalDPS, "Strength", "Dexterity", "Intelligence", "Movement Speed", "Spirit", "Fire Resistance", "Cold Resistance", "Lightning Resistance"}

type OutcomeRequest struct {
	Minimum itemstats.Values
	Goals   GoalSet
	Budget  float64
	Quality int
}

// OutcomeExample is deliberately separate from priced routes. No cost or
// budget feasibility is inferred from this demonstration of a possible path.
type OutcomeExample struct {
	First, If, Then string
	Chance          float64
}

type OutcomePlan struct {
	Example                          *OutcomeExample
	HasThresholds                    bool
	Goals                            GoalSet
	Floor, High                      itemstats.Values
	Complete, Conditional, Estimated bool
	First                            string
	Chance, Reserve, Average         float64
	Reason                           string
}
type OutcomeReport struct {
	Plans    []OutcomePlan
	Examined int
	Limited  bool
	Message  string
}
type outcomeRoll struct {
	id            string
	tier          int
	keep, partial bool
	low, high     []parser.Mod
}

// Render BOTH ends of the accepted band. Multiple sources can give the same
// stat at the same tier. Take the envelope across those sources and better tiers.
func (p *TargetPlanner) outcomeRolls(g GoalSet) map[string][]outcomeRoll {
	raw := map[string]map[int][][2]float64{}
	for _, a := range p.pools {
		if a.assumed {
			continue
		}
		for _, o := range a.outcomes {
			r := o.Added
			if r == nil || r.Tier <= 0 || len(r.Ranges) == 0 || o.P <= 0 {
				continue
			}
			id := targetID(r.Side, r.Text)
			if raw[id] == nil {
				raw[id] = map[int][][2]float64{}
			}
			prev := raw[id][r.Tier]
			if prev == nil {
				prev = slices.Clone(r.Ranges)
			}
			if len(prev) != len(r.Ranges) {
				continue
			}
			for i, n := range r.Ranges {
				prev[i] = [2]float64{min(prev[i][0], n[0], n[1]), max(prev[i][1], n[0], n[1])}
			}
			raw[id][r.Tier] = prev
		}
	}
	bands := map[string][]outcomeRoll{}
	for id, tiers := range raw {
		var span [][2]float64
		for _, t := range slices.Sorted(maps.Keys(tiers)) {
			v := tiers[t]
			floor, constrained := g.Rules.Minimum[id]
			if constrained && max(v[0][0], v[0][1]) < floor {
				continue
			}
			if span == nil {
				span = slices.Clone(v)
			}
			if len(span) != len(v) {
				continue
			}
			for i, n := range v {
				span[i] = [2]float64{min(span[i][0], n[0]), max(span[i][1], n[1])}
			}
			roll := outcomeRoll{id: id, tier: t, partial: constrained && !guarantees(span, floor)}
			side, text, _ := strings.Cut(id, "|")
			for j, dst := range []*[]parser.Mod{&roll.low, &roll.high} {
				ranges := slices.Clone(span)
				for i, b := range span {
					ranges[i] = [2]float64{b[j], b[j]}
				}
				a := parseRollText(p.in.Item, "", &htc.Roll{Side: side, Text: text, Tier: t, Ranges: ranges})
				if a.ok {
					*dst = a.mods
				}
			}
			if len(roll.low) > 0 && len(roll.high) > 0 {
				bands[id] = append(bands[id], roll)
			}
		}
	}
	return bands
}

func (p *TargetPlanner) outcomeBase() ([]parser.Mod, map[string]outcomeRoll) {
	current := map[string]outcomeRoll{}
	var base []parser.Mod
	byHeader := map[int]string{}
	for _, m := range p.it.Mods {
		if m.Header > 0 {
			byHeader[m.Header] = targetID(m.Side, m.Text)
		}
	}
	for _, m := range p.in.Item.Mods {
		id := byHeader[m.Header]
		if id == "" {
			base = append(base, m)
			continue
		}
		r := current[id]
		r.id = id
		r.keep = true
		r.low = append(r.low, m)
		r.high = r.low
		current[id] = r
	}
	return base, current
}

func (p *TargetPlanner) outcomeTotals(base []parser.Mod, rolls []outcomeRoll, q int, high bool) itemstats.Values {
	h := *p.in.Item
	h.Mods = slices.Clone(base)
	for _, r := range rolls {
		if high {
			h.Mods = append(h.Mods, r.high...)
		} else {
			h.Mods = append(h.Mods, r.low...)
		}
	}
	if q > 0 {
		h.Quality = q
	}
	h.Properties, _ = price.ProjectProperties(p.in.Item, &h)
	v := itemstats.Equipped(&h).Stats
	v[ElementalTotal] = v["Fire Resistance"] + v["Cold Resistance"] + v["Lightning Resistance"]
	v[price.PropTotalDPS] = h.Properties[price.PropTotalDPS]
	return v
}
func meets(v, want itemstats.Values) bool {
	for k, x := range want {
		if v[k]+eps < x {
			return false
		}
	}
	return true
}
func outcomeGoals(g GoalSet, rs []outcomeRoll) GoalSet {
	g.Keep = nil
	g.Add = nil
	g.LockedRolls = map[string]string{}
	for _, r := range rs {
		if r.keep {
			g.Keep = append(g.Keep, r.id)
		} else {
			g.Add = append(g.Add, Goal{r.id, r.tier})
		}
	}
	return g
}

// Outcomes enumerates useful families before relaxing thresholds. Unselected
// explicit modifiers contribute zero. Existing rolls used in a floor become
// exact Keep locks. A high-only projection never enters ordinary ranking.
func (p *TargetPlanner) Outcomes(ctx context.Context, req OutcomeRequest) (OutcomeReport, error) {
	var out OutcomeReport
	g := req.Goals
	if len(req.Minimum) == 0 || len(req.Minimum) > 8 || !finite(req.Budget) || req.Budget < 0 || req.Quality < 0 || req.Quality > 20 {
		return out, errors.New("enter 1 to 8 positive totals, a valid budget and quality up to 20")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	for _, id := range g.Keep {
		if !p.mods[id].Current {
			return out, errors.New("a required current modifier is missing")
		}
	}
	for _, a := range g.Add {
		if p.mods[a.ID].ID == "" || slices.Contains(g.Remove, a.ID) || slices.Contains(g.Rules.Avoid, a.ID) {
			return out, errors.New("a required modifier is excluded or missing")
		}
	}
	if len(g.Rules.Any) > 0 {
		return out, errors.New("choose one specific alternative before calculating totals")
	}
	for k, n := range req.Minimum {
		if !slices.Contains(OutcomeStats, k) || !finite(n) || n <= 0 {
			return out, errors.New("invalid stat or minimum")
		}
	}
	for id, lock := range g.LockedRolls {
		if p.mods[id].CurrentText != lock {
			return out, errors.New("a locked roll changed")
		}
	}
	base, current := p.outcomeBase()
	bands := p.outcomeRolls(g)
	var required, choices []outcomeRoll
	limit := map[string]int{}
	for _, x := range g.Add {
		limit[x.ID] = x.Tier
	}
	start := p.outcomeTotals(base, nil, req.Quality, false)
	useful := func(r outcomeRoll) bool {
		v := p.outcomeTotals(base, []outcomeRoll{r}, req.Quality, true)
		for k := range req.Minimum {
			if v[k] > start[k] {
				return true
			}
		}
		return false
	}
	for _, m := range p.Mods() {
		id := m.ID
		if slices.Contains(g.Remove, id) || slices.Contains(g.Rules.Avoid, id) {
			continue
		}
		cur, exists := current[id]
		if slices.Contains(g.Keep, id) || m.Fractured {
			if !exists {
				return out, errors.New("missing current roll")
			}
			required = append(required, cur)
			continue
		}
		rs := bands[id]
		if tier, must := limit[id]; must {
			if exists && (tier == 0 || m.CurrentTier > 0 && m.CurrentTier <= tier) && g.Rules.Minimum[id] == 0 {
				required = append(required, cur)
				continue
			}
			if len(rs) == 0 || tier > 0 && rs[0].tier > tier {
				return out, fmt.Errorf("no eligible roll range for %s", m.Label())
			}
			required = append(required, rs[0])
			continue
		}
		if exists && useful(cur) {
			choices = append(choices, cur)
		}
		if len(rs) > 0 && useful(rs[0]) && (!exists || m.CurrentTier > rs[0].tier) {
			choices = append(choices, rs[0])
		}
	}
	pre, suf := p.Limits()
	var visit func([]outcomeRoll, int)
	visit = func(rs []outcomeRoll, from int) {
		if ctx.Err() != nil {
			return
		}
		if out.Examined >= 12000 {
			out.Limited = true
			return
		}
		a, b := g.Rules.FreePrefixes, g.Rules.FreeSuffixes
		for _, r := range rs {
			if p.mods[r.id].Side == "prefix" {
				a++
			} else {
				b++
			}
		}
		if a > pre || b > suf {
			return
		}
		out.Examined++
		high := p.outcomeTotals(base, rs, req.Quality, true)
		if meets(high, req.Minimum) {
			rs = slices.Clone(rs)
			low := p.outcomeTotals(base, rs, req.Quality, false)
			cond := !meets(low, req.Minimum) || slices.ContainsFunc(rs, func(r outcomeRoll) bool { return r.partial })
			if !cond {
				for i, r := range rs {
					if r.keep {
						continue
					}
					for _, x := range bands[r.id] {
						if t := limit[r.id]; x.partial || t > 0 && x.tier > t {
							break
						}
						old := rs[i]
						rs[i] = x
						v := p.outcomeTotals(base, rs, req.Quality, false)
						if !meets(v, req.Minimum) {
							rs[i] = old
							break
						}
						low = v
					}
				}
			}
			spec := outcomeGoals(g, rs)
			for _, id := range spec.Keep {
				spec.LockedRolls[id] = p.mods[id].CurrentText
			}
			if _, _, _, msg := p.requirements(spec); msg == "" {
				out.Plans = append(out.Plans, OutcomePlan{Goals: spec, Floor: low, High: p.outcomeTotals(base, rs, req.Quality, true), Conditional: cond})
				if !cond {
					return
				}
			}
		}
		for i := from; i < len(choices); i++ {
			c := choices[i]
			if slices.ContainsFunc(rs, func(x outcomeRoll) bool { return x.id == c.id }) {
				continue
			}
			visit(append(rs, c), i+1)
		}
	}
	visit(required, 0)
	if err := ctx.Err(); err != nil {
		return out, err
	}
	sortPlans := func() {
		slices.SortStableFunc(out.Plans, func(x, y OutcomePlan) int {
			if x.Conditional != y.Conditional {
				if x.Conditional {
					return 1
				}
				return -1
			}
			if n := cmp.Compare(y.Chance, x.Chance); n != 0 {
				return n
			}
			if n := cmp.Compare(x.Average, y.Average); n != 0 {
				return n
			}
			if n := cmp.Compare(len(x.Goals.Add), len(y.Goals.Add)); n != 0 {
				return n
			}
			return cmp.Compare(len(x.Goals.Keep), len(y.Goals.Keep))
		})
	}
	sortPlans()
	if len(out.Plans) > 8 {
		out.Plans = out.Plans[:8]
		out.Limited = true
	}
	if len(out.Plans) == 0 {
		out.Message = "No combination in the checked pool reached these totals with the reserved slots and locks. Try freeing a slot, relaxing a total or changing base."
	}
	budget := req.Budget
	if b := p.in.BudgetDivine; b > 0 && (budget == 0 || b < budget) {
		budget = b
	}
	safe, conditional := 0, 0
	for i := range out.Plans {
		plan := &out.Plans[i]
		if plan.Conditional {
			goals, ok := p.conditionalGoals(req, plan.Goals, base, current, bands)
			if !ok {
				plan.Reason = "Needs a favorable roll. Separate modifier minimums cannot express this combination."
				continue
			}
			plan.Goals, plan.HasThresholds = goals, true
			if conditional >= 3 {
				plan.Reason = "Use Compare to check this roll combination."
				continue
			}
			conditional++
			alt, err := p.EstimateRolls(ctx, goals, budget, 8)
			if err != nil {
				if ctx.Err() != nil {
					return out, ctx.Err()
				}
				plan.Reason = err.Error()
				plan.HasThresholds = false
				continue
			}
			if a := alt.Ordinary; a != nil {
				plan.First = a.Action
				plan.Chance = a.Chance
				plan.Average = a.Average
				plan.Reserve = a.Reserve
				plan.Estimated = true
			} else {
				plan.Reason = "No priced route found in eight actions. Check material prices and budget in Compare."
				if err := p.outcomeExample(ctx, plan); err != nil {
					return out, err
				}
			}
			continue
		}
		safe++
		if safe > 4 {
			out.Limited = true
			plan.Reason = "Open Plan to calculate this combination."
			continue
		}
		if len(plan.Goals.Add)+len(plan.Goals.Remove) == 0 && len(p.it.Mods) <= pre+suf-g.Rules.FreePrefixes-g.Rules.FreeSuffixes {
			if s, _, _, msg := p.requirements(plan.Goals); msg == "" && s.finished(s.item(p.it.Rarity, p.it.Mods)) {
				plan.Complete = true
				plan.Chance = 1
				continue
			}
		}
		result, err := p.WithBudget(budget).SolveGoals(ctx, plan.Goals)
		if err != nil {
			return out, err
		}
		if result.Complete {
			plan.Complete = true
			plan.Chance = 1
			continue
		}
		plan.Reason = result.Message
		if result.Partial {
			continue
		}
		for _, route := range result.Routes {
			if !route.Safe() || budget > 0 && route.MaxCost > budget+eps || len(route.Steps) == 0 {
				continue
			}
			if route.Chance > plan.Chance || route.Chance == plan.Chance && route.Cost < plan.Average {
				plan.First = route.Steps[0]
				plan.Reserve = route.MaxCost
				plan.Chance = route.Chance
				plan.Average = route.Cost
				plan.Reason = ""
			}
		}
		if plan.Chance == 0 {
			if plan.Reason == "" {
				plan.Reason = "No fully priced safe route within this budget. Review recovery options."
			}
			if err := p.outcomeExample(ctx, plan); err != nil {
				return out, err
			}
		}
	}
	sortPlans()
	return out, nil
}

// PreviewActions is a separate, unpriced ordinary example, without
// partial tiers, bench rolls or estimated mechanics.
func (p *TargetPlanner) PreviewActions(ctx context.Context, g GoalSet) *OutcomeExample {
	plan := OutcomePlan{Goals: g}
	if p.outcomeExample(ctx, &plan) != nil {
		return nil
	}
	return plan.Example
}
func (p *TargetPlanner) outcomeExample(ctx context.Context, plan *OutcomePlan) error {
	result, err := p.explore(ctx, plan.Goals, 0, 8, retryMode{ignorePrices: true, fractional: plan.Conditional})
	if err != nil {
		return err
	}
	if a := result.Ordinary; a != nil {
		x := &OutcomeExample{First: a.Action, Chance: a.Chance}
		if len(a.Follow) > 0 {
			x.If, x.Then = a.Follow[0].Example, a.Follow[0].Action
		}
		plan.Example = x
		plan.Reason = "No priced route found within the search limits. Check prices and budget in Compare."
	}
	return nil
}

// RollFraction is conditional on rolling this exact tier. Only integer
// first-stat ranges have a known discrete step here.
func (p *TargetPlanner) RollFraction(id string, tier int, floor float64) (float64, bool) {
	if !finite(floor) {
		return 0, false
	}
	var value float64
	seen := false
	for _, a := range p.pools {
		if a.assumed {
			continue
		}
		for _, o := range a.outcomes {
			r := o.Added
			if r == nil || targetID(r.Side, r.Text) != id || r.Tier != tier || len(r.Ranges) == 0 {
				continue
			}
			x, ok := rollShare(r.Ranges, floor)
			if !ok {
				return 0, false
			}
			if seen && math.Abs(x-value) > eps {
				return 0, false
			}
			value, seen = x, true
		}
	}
	return value, seen
}

func rollShare(ranges [][2]float64, floor float64) (float64, bool) {
	if len(ranges) == 0 || !finite(floor) {
		return 0, false
	}
	lo, hi := min(ranges[0][0], ranges[0][1]), max(ranges[0][0], ranges[0][1])
	if math.Trunc(lo) != lo || math.Trunc(hi) != hi {
		return 0, false
	}
	return max(0, hi-max(lo, math.Ceil(floor))+1) / (hi - lo + 1), true
}

// EstimateRolls is a separate sensitivity calculation. Its assumed uniform
// distribution is never used by SolveGoals or the ordinary recovery planner.
func (p *TargetPlanner) EstimateRolls(ctx context.Context, g GoalSet, budget float64, steps int) (RetryPlan, error) {
	plan, err := p.explore(ctx, g, budget, steps, retryMode{fractional: true})
	plan.Bench = nil
	return plan, err
}

func (p *TargetPlanner) conditionalGoals(req OutcomeRequest, g GoalSet, base []parser.Mod, current map[string]outcomeRoll, bands map[string][]outcomeRoll) (GoalSet, bool) {
	floors := maps.Clone(g.Rules.Minimum)
	if floors == nil {
		floors = map[string]float64{}
	}
	var rolls []outcomeRoll
	for _, id := range g.Keep {
		rolls = append(rolls, current[id])
	}
	for _, a := range g.Add {
		i := slices.IndexFunc(bands[a.ID], func(r outcomeRoll) bool { return r.tier == a.Tier })
		if i < 0 {
			return g, false
		}
		r := bands[a.ID][i]
		if len(r.high) == 1 && len(r.high[0].Values) == 1 && len(r.low) == 1 && len(r.low[0].Values) == 1 {
			hi := r.high[0].Values[0]
			if hi > 0 && math.Trunc(hi) == hi {
				r.low = r.high
				floors[a.ID] = hi
			}
		}
		rolls = append(rolls, r)
	}
	if !meets(p.outcomeTotals(base, rolls, req.Quality, false), req.Minimum) {
		return g, false
	}
	for i, r := range rolls {
		if r.keep || floors[r.id] <= 0 || len(r.high) != 1 || len(r.high[0].Values) != 1 {
			continue
		}
		side, text, _ := strings.Cut(r.id, "|")
		lo := max(1., math.Ceil(req.Goals.Rules.Minimum[r.id]))
		hi := floors[r.id]
		for lo < hi {
			mid := math.Floor((lo + hi) / 2)
			a := parseRollText(p.in.Item, "", &htc.Roll{Side: side, Text: text, Tier: r.tier, Ranges: [][2]float64{{mid, mid}}})
			if !a.ok {
				return g, false
			}
			rolls[i].low = a.mods
			if meets(p.outcomeTotals(base, rolls, req.Quality, false), req.Minimum) {
				hi = mid
				r.low = a.mods
			} else {
				lo = mid + 1
			}
		}
		rolls[i] = r
		floors[r.id] = hi
	}
	g.Rules.Minimum = floors
	return g, true
}
