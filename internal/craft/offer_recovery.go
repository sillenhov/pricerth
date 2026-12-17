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
	if a.Offers < 2 || a.Step.Currency != "desecrate" || !s.safe(mods, targetAction{outcomes: a.Outcomes}) {
		return 0
	}
	type event struct{ mass, hit float64 }
	by := map[int]event{}
	placed := s.placements(mods)
	total := 0.
	for _, o := range a.Outcomes {
		if o.Removed < -1 || o.Removed >= len(mods) || o.P < 0 || !finite(o.P) || o.Added == nil {
			return 0
		}
		if o.Removed >= 0 && (mods[o.Removed].Fractured || placed[o.Removed]&s.held != 0) {
			return 0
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
		return 0
	}
	var chance float64
	for i := -1; i < len(mods); i++ {
		if entry := by[i]; entry.hit > 0 {
			chance += entry.mass * (1 - math.Pow(1-entry.hit/entry.mass, float64(a.Offers)))
		}
	}
	return min(1, chance)
}

// Independently compare an immediate reveal and a reveal after removing
// a desecrated affix. No reported mark interaction enters this search.
func (p *TargetPlanner) offerStrategies(ctx context.Context, g GoalSet, budget float64) ([]Strategy, error) {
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
	evaluate := func(q *TargetPlanner, actions []CraftAction, setup string, cost, reach float64) {
		for _, a := range actions {
			total := cost + a.Cost
			if !a.Known || !finite(total) || total <= 0 || budget > 0 && total > budget+eps {
				continue
			}
			chance := reach * offerChance(s, q.it.Mods, a)
			if chance <= 0 {
				continue
			}
			first, _, _ := strings.Cut(a.Name, "\n")
			steps := []string{first, fmt.Sprintf("Check all %d offers. Stop if none meets your remaining goals.", a.Offers)}
			if setup != "" {
				steps = append([]string{setup}, steps...)
			}
			out = append(out, Strategy{Title: "Abyss · " + first, Steps: steps, Cost: total, Known: true, Chance: chance, OddsKnown: true, Evidence: "Estimated", Detail: "Assumes independent offers after a single removal. Reserve covers both actions if a setup is needed. A miss can change the item."})
		}
	}
	evaluate(p, actions, "", 0, 1)
	i := factsOf(p.it).desecratedIdx
	if i >= 0 && !p.it.Mods[i].Fractured && s.matchPlaced(p.it.Mods[i])&s.held == 0 {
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
		for _, x := range choices[:min(len(choices), 3)] {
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
			evaluate(q, follow, step, a.Cost, o.P)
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
