package craft

import (
	"context"
	"fmt"
	"math/bits"
	"slices"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Only explicitly selected removals are candidates for permanent replacement.
// The ordinary single-mark comparison lives in TargetResult.Marks.
func (p *TargetPlanner) markStrategies(ad *advisor, goals targetSet) []Strategy {
	it := p.in.Item
	if goals.remove == 0 || it == nil || !it.Advanced || it.Rarity != parser.RarityRare ||
		!equipment(it) || it.ItemLevel <= 0 || len(it.Dropped) != 0 {
		return nil
	}
	if _, stop := itemGate(it); stop {
		return nil
	}
	start := p.State()
	if start.Fractured() || len(start.Pending) > 0 {
		return nil
	}
	locks := make(map[int]bool)
	var marked []htc.Placed
	var reports []string
	for _, m := range start.Affixes {
		id := targetID(m.Side, m.Text)
		if goals.keep[id] {
			locks[m.Header] = true
		}
		if goals.masks[id]&goals.remove == 0 {
			continue
		}
		switch MarkEvidence(m) {
		case "Reported":
			origin := "essence-crafted"
			if m.Desecrated {
				origin = "desecrated"
			}
			reports = append(reports, "Check whether the mark picker accepts the "+origin+" "+m.Side+" · "+p.mods[id].CurrentText+".")
		case "Verified":
			if !slices.ContainsFunc(it.Mods, func(x parser.Mod) bool { return x.Header == m.Header && x.Type == parser.ModExplicit }) {
				return nil
			}
		default:
			return nil
		}
		marked = append(marked, m)
	}
	if len(marked) != bits.OnesCount(goals.remove) {
		return nil
	}
	if len(reports) > 0 {
		return []Strategy{{
			Title: "Forgemark eligibility check", Evidence: "Reported", Steps: reports,
			Detail: "Players report replacing these modifiers. Eligibility and a repeat craft before reforging are unconfirmed. No success odds are available.",
		}}
	}
	var prefixes uint
	for i, g := range goals.goals {
		if p.mods[g.ID].Side == "prefix" {
			prefixes |= 1 << i
		}
	}
	n := len(marked)
	prefixSlots := 0
	for _, m := range marked {
		if m.Side == "prefix" {
			prefixSlots++
		}
	}
	if bits.OnesCount(goals.want&prefixes) > prefixSlots || bits.OnesCount(goals.want&^prefixes) > n-prefixSlots {
		return []Strategy{{
			Title: "Forgemark setup only", Evidence: "Unsupported",
			Detail: "The marked slots cannot supply all requested modifiers on their required sides. A replacement becomes permanent. No follow-up is assumed.",
		}}
	}
	if n == 1 {
		return nil
	}
	var pool []htc.Outcome
	for _, a := range p.pools {
		if a.step.Currency == "exalt" && a.step.Strength == "" && a.step.Omen == "" {
			pool = a.outcomes
			break
		}
	}
	var strategies []Strategy
	// Reordering marks on the same side and grade cannot change the pool.
	// Every assignment removes the same headers, so one cache serves them all.
	orderCache := make(map[markOrder]float64)
	// Large mixed sets compete for one fixed work allowance. Every retained
	// order must finish its complete conditional probability calculation.
	allowance := 120000
	tested := 0
	compare := func(state CraftState) (float64, float64, bool) {
		if n > 3 {
			if tested >= 36 || allowance <= 0 {
				return 0, 0, false
			}
			tested++
			return pairedOrders(state, func(x CraftState) (float64, bool) {
				return markChanceBounded(ad.ctx, x, goals, prefixes, pool, &allowance)
			})
		}
		return markRange(state, orderCache, func(x CraftState) (float64, bool) {
			return markSetChance(ad.ctx, x, goals, prefixes, pool)
		})
	}
	mats, _, _ := slotGrades(markSlot(it), it.ItemLevel)
	for _, mat := range mats {
		if ad.ctx.Err() != nil {
			return nil
		}
		state := start
		var steps []string
		for _, m := range marked {
			next, err := state.Mark(m.Header, mat.Name, locks)
			if err != nil {
				return nil
			}
			state = next
			steps = append(steps, "Use "+mat.Name+" on the "+m.Side+" · "+strings.Join(m.Lines, " / ")+".")
		}
		u := ad.use(mat.Name)
		total := u.Each * float64(n)
		if u.Known && p.in.BudgetDivine > 0 && total > p.in.BudgetDivine+eps {
			continue
		}
		grade := state.Pending[0].Name
		if mat.Floor > 0 {
			grade += fmt.Sprintf(" · modifier level %d+", mat.Floor)
		}
		steps = append(steps, "Reforge all marked slots together. Every replacement is permanent, even a miss.")
		s := Strategy{
			Title: fmt.Sprintf("%d × %s · %s", n, mat.Name, grade), Steps: steps,
			Evidence: "Estimated", Known: u.Known && finite(total),
			Detail: "Chance of all goals using ordinary weights. Assumes all marked slots clear first, then roll on their original sides in item order. The bench order and weights are unknown. This set uses one grade.",
		}
		if s.Known {
			s.Cost = total
		}
		if n <= 3 {
			low, high, ok := compare(state)
			s.Chance, s.OddsKnown = low, ok
			s.Detail = markRangeText(low, high)
		} else {
			s.Chance, s.OddsKnown = markSetChance(ad.ctx, state, goals, prefixes, pool)
		}
		if !s.OddsKnown {
			s.Evidence = "Unsupported"
			s.Detail = "Material cost only. A complete replacement distribution is unavailable. The bench order and weights are unknown."
			s.Steps = nil
		} else if s.Chance == 0 {
			s.Title += " · setup only"
			s.Detail = "At least one modeled roll order cannot meet every goal. The actual bench pool is unknown."
			s.Steps = nil
		}
		strategies = append(strategies, s)
	}
	// Compare priced mixtures separately and only when their distribution
	// can be enumerated in full. An unknown price cannot win this comparison.
	if n <= 6 && len(mats) > 1 {
		var best *Strategy
		var evaluate func(int, CraftState, float64, []string)
		evaluate = func(i int, state CraftState, cost float64, steps []string) {
			if ad.ctx.Err() != nil || p.in.BudgetDivine > 0 && cost > p.in.BudgetDivine+eps {
				return
			}
			if i == n {
				if !slices.ContainsFunc(state.Pending, func(m PendingMark) bool { return m.Floor != state.Pending[0].Floor }) {
					return
				}
				chance, high, ok := compare(state)
				if !ok || chance <= 0 {
					return
				}
				if best != nil && (chance < best.Chance || chance == best.Chance && cost >= best.Cost) {
					return
				}
				detail := "Best minimum chance among priced mixes. Mixed grades are unconfirmed. " + markRangeText(chance, high)
				if n > 3 {
					detail = fmt.Sprintf("Limited search · best of tested priced mixes only. Item order and reverse order give %.4g%% to %.4g%%. Showing the lower result. Other orders may fall outside this range. Assumes ordinary weights. Mixed grades and bench order are unconfirmed.", 100*chance, 100*high)
				}
				best = &Strategy{Title: "Mixed Forgemark grades · permanent", Evidence: "Estimated", Chance: chance, OddsKnown: true, Known: true, Cost: cost,
					Detail: detail,
					Steps:  append(slices.Clone(steps), "Reforge together only if the bench accepts the mix. Replacements become permanent.")}
				return
			}
			m := marked[i]
			for _, mat := range mats {
				// Compare one assignment per set of grades on each side.
				if n > 3 && slices.ContainsFunc(state.Pending, func(old PendingMark) bool { return old.Side == m.Side && old.Floor > mat.Floor }) {
					continue
				}
				u := ad.use(mat.Name)
				if !u.Known || u.Each <= 0 || !finite(cost+u.Each) {
					continue
				}
				next, err := state.Mark(m.Header, mat.Name, locks)
				if err != nil {
					continue
				}
				evaluate(i+1, next, cost+u.Each, append(steps, "Use "+mat.Name+" on the "+m.Side+" · "+strings.Join(m.Lines, " / ")+"."))
			}
		}
		evaluate(0, start, 0, nil)
		if best != nil {
			strategies = append(strategies, *best)
		} else if n > 3 && tested > 0 && (allowance <= 0 || tested >= 36) {
			strategies = append(strategies, Strategy{Title: "Mixed Forgemark grades", Evidence: "Unsupported", Detail: "No complete positive estimate within the search limit. Fewer marked slots reduce the number of possible outcomes."})
		}
	}
	return strategies
}

func pairedOrders(s CraftState, chance func(CraftState) (float64, bool)) (float64, float64, bool) {
	a, ok := chance(s)
	if !ok {
		return 0, 0, false
	}
	s.Pending = slices.Clone(s.Pending)
	slices.Reverse(s.Pending)
	b, ok := chance(s)
	if !ok {
		return 0, 0, false
	}
	return min(a, b), max(a, b), true
}

type markOrder [3]struct {
	side  string
	floor int
}

// Compare each possible roll order without assuming an ordering distribution.
// Reject partial results if even one permutation cannot be evaluated.
func markRange(state CraftState, cache map[markOrder]float64, chance func(CraftState) (float64, bool)) (float64, float64, bool) {
	if len(state.Pending) == 0 || len(state.Pending) > 3 {
		return 0, 0, false
	}
	state.Pending = slices.Clone(state.Pending)
	low, high := 1., 0.
	var visit func(int) bool
	visit = func(i int) bool {
		if i < len(state.Pending) {
			m := state.Pending
			for j := i; j < len(m); j++ {
				m[i], m[j] = m[j], m[i]
				if !visit(i + 1) {
					return false
				}
				m[i], m[j] = m[j], m[i]
			}
			return true
		}
		var k markOrder
		for j, m := range state.Pending {
			k[j].side, k[j].floor = m.Side, m.Floor
		}
		prob, ok := cache[k]
		if !ok {
			prob, ok = chance(state)
			if !ok {
				return false
			}
			cache[k] = prob
		}
		low, high = min(low, prob), max(high, prob)
		return true
	}
	if !visit(0) {
		return 0, 0, false
	}
	return low, high, true
}

func markRangeText(low, high float64) string {
	return fmt.Sprintf("All roll orders, including item order · %.4g%% to %.4g%%. Showing the lowest estimate. Assumes ordinary weights and same-side rolls after clearing all marks. Bench rules are uncertain.", 100*low, 100*high)
}

// markSetChance conditions each roll on all retained affixes and earlier
// replacements. A wrong tier or a return of any unwanted family still
// contributes its full mass to the denominator. The bench is not modeled as
// independent rolls, and no random removal probability is charged.
func markSetChance(ctx context.Context, state CraftState, goals targetSet, prefixes uint, pool []htc.Outcome) (float64, bool) {
	return markChanceBounded(ctx, state, goals, prefixes, pool, nil)
}
func markChanceBounded(ctx context.Context, state CraftState, goals targetSet, prefixes uint, pool []htc.Outcome, allowance *int) (float64, bool) {
	if ctx.Err() != nil || len(state.Pending) == 0 || len(pool) == 0 {
		return 0, false
	}
	// A family can have different hit and miss mass at each grade.
	// The conflict mask, however, must span every grade of that family.
	held := routeItem{mods: state.Affixes}
	var groups []poolGroup
	var floors []int
	for _, pending := range state.Pending {
		if slices.Contains(floors, pending.Floor) {
			continue
		}
		var ordinary targetAction
		for _, o := range pool {
			r := o.Added
			if r == nil || r.ModID == "" || !finite(o.P) || o.P < 0 || r.Essence != "" || r.Source != "" && r.Source != "normal" || r.Side != "prefix" && r.Side != "suffix" {
				return 0, false
			}
			if r.ItemLevel >= pending.Floor && o.P > 0 {
				ordinary.outcomes = append(ordinary.outcomes, o)
			}
		}
		for _, g := range goals.compile(ordinary).groups {
			if !held.excludes(g.mod) {
				groups = append(groups, g)
				floors = append(floors, pending.Floor)
			}
		}
	}
	// Precompute the families blocked by each possible roll, including
	// exclusions shared across sides. Counts allow overlapping groups.
	conflicts := make([][]int, len(groups))
	for i, g := range groups {
		if ctx.Err() != nil {
			return 0, false
		}
		item := routeItem{mods: []htc.Placed{g.mod}}
		for j, other := range groups {
			if item.excludes(other.mod) {
				conflicts[i] = append(conflicts[i], j)
			}
		}
	}
	remaining := make([]map[string]int, len(state.Pending))
	for i := range state.Pending {
		remaining[i] = map[string]int{}
		for _, pending := range state.Pending[i:] {
			remaining[i][pending.Side]++
		}
	}
	type key struct {
		index   int
		want    uint
		blocked string
	}
	memo := make(map[key]float64)
	blocked := make([]byte, len(groups))
	var draw func(int, uint) (float64, bool)
	draw = func(i int, want uint) (float64, bool) {
		if ctx.Err() != nil {
			return 0, false
		}
		if i == len(state.Pending) {
			if want == 0 {
				return 1, true
			}
			return 0, true
		}
		side := state.Pending[i].Side
		needed := want & prefixes
		if side == "suffix" {
			needed = want &^ prefixes
		}
		free := remaining[i][side] > bits.OnesCount(needed)
		// Different roll orders often leave the exact same legal pool.
		// Only exclusions on sides with pending slots affect future draws.
		mask := make([]byte, len(groups))
		for j, g := range groups {
			if blocked[j] > 0 && remaining[i][g.mod.Side] > 0 {
				mask[j] = 1
			}
		}
		k := key{i, want, string(mask)}
		if chance, ok := memo[k]; ok {
			return chance, true
		}
		// Keep the interactive planner responsive on unusually wide pools.
		// A partial enumeration must never be shown as an estimate.
		if allowance != nil {
			if *allowance <= 0 {
				return 0, false
			}
			*allowance--
		}
		if len(memo) >= 30000 {
			return 0, false
		}
		var mass, success float64
		for j, g := range groups {
			if blocked[j] > 0 || g.mod.Side != side || floors[j] != state.Pending[i].Floor {
				continue
			}
			mass += g.mass
			if g.goal&goals.remove != 0 {
				continue
			}
			hit := 0.0
			if g.goal&want != 0 {
				hit = g.hit
			}
			if hit == 0 && !free {
				continue
			}
			for _, id := range conflicts[j] {
				blocked[id]++
			}
			if hit > 0 {
				next, ok := draw(i+1, want&^g.goal)
				if !ok {
					return 0, false
				}
				success += hit * next
			}
			if free && g.mass > hit {
				next, ok := draw(i+1, want)
				if !ok {
					return 0, false
				}
				success += (g.mass - hit) * next
			}
			for _, id := range conflicts[j] {
				blocked[id]--
			}
		}
		if mass <= 0 || !finite(mass) || !finite(success) {
			return 0, false
		}
		memo[k] = min(1, success/mass)
		return memo[k], true
	}
	return draw(0, goals.want)
}
