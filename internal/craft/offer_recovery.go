package craft

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"pricerth/internal/htc"
)

// Removal happens once, before the choice of offers. Model draws within
// that group only. Choosing a particular offer never chooses the removal.
func offerChance(s targetSet, mods []htc.Placed, a CraftAction) float64 {
	hit, _ := offerBranches(s, mods, a, -2)
	return hit
}

// retry is the joint probability of removing exactly the recoverable affix
// (or adding into a free slot for -1) and missing on all the offers.
func offerBranches(s targetSet, mods []htc.Placed, a CraftAction, recoverable int) (hit, retry float64) {
	if a.Offers < 2 || a.Step.Currency != "desecrate" || !s.safe(mods, targetAction{outcomes: a.Outcomes}) {
		return 0, 0
	}
	type event struct{ mass, hit float64 }
	by := map[int]event{}
	placed := s.placements(mods)
	total := 0.
	for _, o := range a.Outcomes {
		if o.Removed < -1 || o.Removed >= len(mods) || o.P < 0 || !finite(o.P) || o.Added == nil {
			return 0, 0
		}
		if o.Removed >= 0 && (mods[o.Removed].Fractured || placed[o.Removed]&s.held != 0) {
			return 0, 0
		}
		entry := by[o.Removed]
		entry.mass += o.P
		total += o.P
		if s.after(placed, o) == s.all && s.fitsAfter(mods, o, a.Step) {
			entry.hit += o.P
		}
		by[o.Removed] = entry
	}
	if math.Abs(total-1) > 1e-6 {
		return 0, 0
	}
	var chance float64
	for i := -1; i < len(mods); i++ {
		if entry := by[i]; entry.mass > 0 {
			miss := entry.mass * math.Pow(max(0, 1-entry.hit/entry.mass), float64(a.Offers))
			chance += entry.mass - miss
			if i == recoverable {
				retry = miss
			}
		}
	}
	return min(1, chance), min(1-chance, retry)
}

// Only count the repeat Perfect Essence branch when every possible roll
// in the replaced slot leaves the same side count and no group conflict.
// All other removals remain terminal and retain their probability mass.
func sameEssenceSlot(m htc.Placed, outcomes []htc.Outcome, slot int) bool {
	found := false
	held := routeItem{mods: []htc.Placed{m}}
	for _, o := range outcomes {
		if o.Removed != slot || o.P <= 0 {
			continue
		}
		r := o.Added
		if r == nil || r.Side != m.Side || r.Essence != "" || held.excludes(htc.Placed{ModID: r.ModID, Groups: r.Groups}) {
			return false
		}
		found = true
	}
	return found
}

type loopEstimate struct {
	n                     int
	win, average, reserve float64
}

// The first setup is always paid. A reset is charged only on recoverable
// misses and only when a further reveal fits both limits.
func offerLoop(steps int, budget, setup, reach, draw, hit, reset, miss, restored float64) loopEstimate {
	loop := loopEstimate{average: setup, reserve: setup}
	if reset <= 0 || draw <= 0 || hit <= 0 || miss <= 0 || restored <= 0 || hit+miss > 1+eps || reach <= 0 || reach > 1 || restored > 1 {
		return loop
	}
	for ; steps > 0 && reach > 0; steps -= 2 {
		price := draw
		if loop.n > 0 {
			price += reset
		}
		if !finite(loop.reserve+price) || budget > 0 && loop.reserve+price > budget+eps {
			break
		}
		if loop.n > 0 {
			loop.average += reach * miss * reset
			reach *= miss * restored
		}
		loop.average += reach * draw
		loop.win = min(1., loop.win+reach*hit)
		loop.reserve += price
		loop.n++
	}
	return loop
}

// Independently compare an immediate reveal and a reveal after removing
// a desecrated affix. No reported mark interaction enters this search.
func (p *TargetPlanner) offerStrategies(ctx context.Context, g GoalSet, budget float64, limit int) ([]Strategy, error) {
	if p.it.Rarity != "rare" {
		return nil, nil
	}
	s, _, _, msg := p.requirements(g)
	if msg != "" || s.finished(s.item(p.it.Rarity, p.it.Mods)) {
		return nil, nil
	}
	actions, err := p.Actions(ctx, g.Keep)
	if err != nil {
		return nil, err
	}
	var out []Strategy
	// A bone adds exactly one desecrated header to a clean open slot.
	// Light can only return to the same state if no roll was displaced.
	light := variant{step: lightStep}
	ad := advisor{ctx: ctx, in: p.in, costs: map[string]Use{}}

	evaluate := func(q *TargetPlanner, actions []CraftAction, setup string, cost, reach float64, essence *htc.Roll) {
		used := 0
		if setup != "" {
			used = 1
		}
		if limit <= used || factsOf(q.it).desecrated != 0 {
			return
		}
		var cycles []offerCycle
		for _, a := range actions {
			total := cost + a.Cost
			if !a.Known || !finite(total) || total <= 0 || budget > 0 && total > budget+eps {
				continue
			}
			if a.Step.Currency != "desecrate" {
				continue
			}
			hit, openMiss := offerBranches(s, q.it.Mods, a, -1)
			chance := reach * hit
			if chance <= 0 {
				continue
			}
			first, _, _ := strings.Cut(a.Name, "\n")
			steps := []string{first, fmt.Sprintf("Check all %d offers. Stop if none meets your remaining goals.", a.Offers)}
			if setup != "" {
				steps = append([]string{setup}, steps...)
			}
			out = append(out, Strategy{Title: "Abyss · " + first, Steps: steps, Cost: total, Known: true, Chance: chance, OddsKnown: true, Evidence: "Estimated", Detail: "Assumes independent offers after a single removal. Reserve covers both actions if a setup is needed. A miss can change the item."})
			if limit-used < 3 {
				continue
			}
			addLoop := func(reset string, resetCost, miss, resetChance float64) {
				if miss > 0 && resetChance > 0 && resetCost > 0 && a.Cost > 0 && hit+miss <= 1+eps {
					cycles = append(cycles, offerCycle{name: first, reset: reset, draw: a.Cost, hit: hit, resetCost: resetCost, miss: miss, restore: resetChance})
				}
				loop := offerLoop(limit-used, budget, cost, reach, a.Cost, hit, resetCost, miss, resetChance)
				if loop.n < 2 || loop.win <= chance {
					return
				}
				plan := slices.Clone(steps[:len(steps)-1])
				plan = append(plan, fmt.Sprintf("Check all %d offers. Stop on success or after %d reveals.", a.Offers, loop.n), reset, "Repeat the reveal only if the previous state was restored. Stop on any other change.")
				out = append(out, Strategy{Title: fmt.Sprintf("Up to %d reveals · %s", loop.n, first), Steps: plan, Cost: loop.reserve, Known: true, Chance: loop.win, OddsKnown: true, Evidence: "Estimated",
					Detail: fmt.Sprintf("Average spend %.4g div. Assumes independent offers and repeatable weights. Reserve includes every reset before the last reveal. A final miss stays on the item.", loop.average)})
			}
			if openMiss > 0 {
				if light.uses == nil {
					ad.price(&light)
				}
				if light.costKnown {
					addLoop("On a miss in an open slot, activate Omen of Light and use Orb of Annulment on the new desecrated modifier.", light.cost, openMiss, 1)
				}
			}
			// A replacement may remove the very essence used for setup.
			// Only replay that action if its removal pool is unchanged.
			if essence != nil {
				j := slices.IndexFunc(q.it.Mods, func(m htc.Placed) bool { return m.Crafted && m.Side == essence.Side && m.Text == essence.Text })
				if j >= 0 && sameEssenceSlot(q.it.Mods[j], a.Outcomes, j) {
					_, miss := offerBranches(s, q.it.Mods, a, j)
					addLoop("Only if the reveal replaced the new essence on the same side, repeat step 1 on a miss.", cost, miss, reach)
				}
			}
		}
		if len(cycles) > 1 {
			if mix, ok := switchReveals(ctx, cycles, setup, cost, reach, budget, limit-used); ok {
				out = append(out, mix)
			}
		}
	}
	evaluate(p, actions, "", 0, 1, nil)
	i := factsOf(p.it).desecratedIdx
	if limit >= 2 && i >= 0 && !p.it.Mods[i].Fractured && s.matchPlaced(p.it.Mods[i])&s.held == 0 {
		type setup struct {
			a     CraftAction
			index int
		}
		var choices []setup
		for _, a := range actions {
			if !a.Known || a.Cost <= 0 || budget > 0 && a.Cost >= budget || a.Evidence != "Verified" || a.Step.Omen != omenLight && a.Step.Currency != "perfect-essence" {
				continue
			}
			safe := true
			j := -1
			for k, o := range a.Outcomes {
				if o.Removed >= 0 && (o.Removed >= len(p.it.Mods) || s.matchPlaced(p.it.Mods[o.Removed])&s.held != 0) {
					safe = false
					break
				}
				if o.Removed == i && o.P > 0 {
					j = k
				}
			}
			if safe && j >= 0 {
				choices = append(choices, setup{a, j})
			}
		}
		slices.SortStableFunc(choices, func(a, b setup) int {
			if (a.a.Step.Omen == omenLight) != (b.a.Step.Omen == omenLight) {
				if a.a.Step.Omen == omenLight {
					return -1
				}
				return 1
			}
			return cmp.Compare(a.a.Cost/a.a.Outcomes[a.index].P, b.a.Cost/b.a.Outcomes[b.index].P)
		})
		setupLimit := 3
		if limit > 48 {
			setupLimit = 8
		}
		for _, x := range choices[:min(len(choices), setupLimit)] {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			a := x.a
			o := a.Outcomes[x.index]
			// A representative roll cannot establish a numeric minimum.
			if o.Added != nil && len(g.Rules.Minimum) > 0 {
				continue
			}
			it, e := p.Preview(a, x.index)
			if e != nil {
				continue
			}
			q, e := p.ForItem(ctx, it)
			if e != nil || factsOf(q.it).desecratedIdx >= 0 || s.finished(s.item(q.it.Rarity, q.it.Mods)) {
				continue
			}
			follow, e := q.Actions(ctx, g.Keep)
			if e != nil {
				continue
			}
			step := fmt.Sprintf("%s. Continue only if the desecrated roll was removed (%.3g%%).", a.Name, 100*o.P)
			essence := o.Added
			if essence != nil && essence.Side != p.it.Mods[i].Side {
				essence = nil
			}
			evaluate(q, follow, step, a.Cost, o.P, essence)
		}
	}
	slices.SortStableFunc(out, func(a, b Strategy) int {
		if a.Chance == b.Chance {
			return cmp.Compare(a.Cost, b.Cost)
		}
		return cmp.Compare(b.Chance, a.Chance)
	})
	var frontier []Strategy
	for _, x := range out {
		if len(frontier) == 0 || x.Cost < frontier[len(frontier)-1].Cost {
			frontier = append(frontier, x)
		}
	}
	return frontier, ctx.Err()
}
