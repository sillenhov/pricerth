package craft

import (
	"fmt"
	"math"
	"math/bits"
	"slices"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// Each miss leaves exactly one replaceable roll. Removing it restores
// the same underlying pool, so the next attempt has the same chance.
type retryTrial struct {
	slot          int
	hit           float64
	first, repeat float64
	known         bool
	method        string
	steps         []string
}

// retrySlot verifies the entire removal selector, including outcomes that
// miss. Whittling and Light depend on the old roll and cannot be repeated.
func retrySlot(mods []htc.Placed, a targetAction, goals targetSet) (int, bool) {
	if len(a.outcomes) == 0 || !goals.safe(mods, a) {
		return -1, false
	}
	idx := a.outcomes[0].Removed
	if idx < 0 || idx >= len(mods) || mods[idx].Fractured {
		return -1, false
	}
	m := mods[idx]
	if goals.match(targetID(m.Side, m.Text), m.Tier)&goals.held != 0 {
		return -1, false
	}
	if a.step.Omen != "" {
		kind := "Annulment"
		if a.step.Currency == "chaos" {
			kind = "Erasure"
		}
		var check htc.Step
		removal{side: m.Side}.omen(&check, kind)
		if a.step.Omen != check.Omen || a.step.OmenName != check.OmenName {
			return -1, false
		}
	}
	for i, other := range mods {
		if i != idx && !other.Fractured && (a.step.Omen == "" || other.Side == m.Side) {
			return -1, false
		}
	}
	var mass float64
	for _, o := range a.outcomes {
		if o.Removed != idx || o.P < 0 || !finite(o.P) || a.step.Currency == "annul" && o.Added != nil {
			return -1, false
		}
		mass += o.P
	}
	return idx, math.Abs(mass-1) < 1e-8
}

// A sided removal controls which affix disappears, not necessarily
// which side receives the new roll. If even one miss escapes the selector
// the item cannot be restored by this same sequence.
func retryRoll(goals targetSet, mods []htc.Placed, a targetAction, removed int, side string) (float64, htc.Outcome) {
	placed := goals.placements(mods)
	var hit, mass float64
	var miss htc.Outcome
	for _, o := range a.outcomes {
		r := o.Added
		if o.Removed != removed || r == nil || r.Essence != "" || r.Source != "" && r.Source != "normal" || o.P < 0 || !finite(o.P) {
			return 0, htc.Outcome{}
		}
		mass += o.P
		if goals.after(placed, o) == goals.all {
			hit += o.P
		} else if o.P > 0 {
			if side != "" && r.Side != side {
				return 0, htc.Outcome{}
			}
			if miss.Added == nil {
				miss = o
			}
		}
	}
	if math.Abs(mass-1) >= 1e-8 || hit <= 0 || miss.Added == nil {
		return 0, htc.Outcome{}
	}
	return min(hit/mass, math.Nextafter(1, 0)), miss
}

func retryUse(step htc.Step) string {
	if step.OmenName != "" {
		return targetStepName(step) + "."
	}
	return "Use " + step.Name + "."
}

func (p *TargetPlanner) recovery(ad *advisor, goals targetSet) []Strategy {
	if p.in.Item == nil || p.in.Item.Rarity != parser.RarityRare || bits.OnesCount(goals.want) != 1 || bits.OnesCount(goals.remove) > 1 {
		return nil
	}
	g := goals.goals[bits.TrailingZeros(goals.want)]
	label := p.mods[g.ID].Label()
	if g.Tier > 0 {
		label += fmt.Sprintf(" at T%d or better", g.Tier)
	}
	var trials []retryTrial
	add := func(roll, annul htc.Step, hit float64, open bool, slot int) {
		price := variant{step: roll}
		ad.price(&price)
		t := retryTrial{slot: slot, hit: hit, first: price.cost, repeat: price.cost, known: price.costKnown, method: "Chaos", steps: []string{retryUse(roll)}}
		if annul.Currency != "" {
			clean := variant{step: annul}
			ad.price(&clean)
			t.method = "Annul and add"
			t.repeat += clean.cost
			t.known = t.known && clean.costKnown
			if open {
				t.steps = append(t.steps, "Skip cleanup on a hit or the final miss. Otherwise clear the new roll. "+retryUse(annul))
			} else {
				t.first += clean.cost
				t.steps = append([]string{retryUse(annul)}, t.steps...)
			}
		}
		t.steps = append(t.steps, "Stop when you get "+label+". Repeat only on a miss while rolls remain. Recheck if any other modifier changes.")
		trials = append(trials, t)
	}
	for _, a := range p.choices {
		if ad.ctx.Err() != nil {
			return nil
		}
		switch a.step.Currency {
		case "chaos", "annul":
			idx, ok := retrySlot(p.it.Mods, a, goals)
			if !ok {
				continue
			}
			m := p.it.Mods[idx]
			if goals.remove != 0 && goals.masks[targetID(m.Side, m.Text)]&goals.remove == 0 {
				continue
			}
			side := ""
			if a.step.Omen != "" {
				side = m.Side
			}
			if a.step.Currency == "chaos" {
				if hit, _ := retryRoll(goals, p.it.Mods, a, idx, side); hit > 0 {
					add(a.step, htc.Step{}, hit, false, idx)
				}
				continue
			}
			if p.in.Engine == nil {
				continue
			}
			state, err := p.continuation(ad.ctx, a.step, a.outcomes[0], false)
			if err != nil || state == nil {
				continue
			}
			for _, b := range state.actions {
				if b.step.Currency == "exalt" {
					if hit, _ := retryRoll(goals, state.mods, b, -1, side); hit > 0 {
						add(b.step, a.step, hit, false, idx)
					}
				}
			}
		case "exalt":
			if goals.remove != 0 || p.in.Engine == nil {
				continue
			}
			hit, miss := retryRoll(goals, p.it.Mods, a, -1, "")
			if hit == 0 || slices.ContainsFunc(p.it.Mods, func(m htc.Placed) bool {
				return !m.Fractured && m.Side == miss.Added.Side
			}) {
				continue
			}
			// Verify the cleanup against a real miss. Ordinary annuls depend
			// only on side and fractures, both checked for every other miss.
			state, err := p.continuation(ad.ctx, a.step, miss, false)
			if err != nil || state == nil {
				continue
			}
			for _, b := range state.actions {
				if b.step.Currency != "annul" {
					continue
				}
				idx, ok := retrySlot(state.mods, b, goals)
				if !ok || state.mods[idx].ModID != miss.Added.ModID {
					continue
				}
				if b.step.Omen != "" {
					if valid, _ := retryRoll(goals, p.it.Mods, a, -1, miss.Added.Side); valid == 0 {
						continue
					}
				}
				add(a.step, b.step, hit, true, -1)
			}
		}
	}
	return recoveryChoices(trials, p.in.BudgetDivine)
}

// Compare identical-trial policies separately for each method. The first
// roll in an open slot needs no annul. Stop before buying another cleanup
// unless the budget also covers the next roll.
func recoveryChoices(trials []retryTrial, budget float64) []Strategy {
	var out []Strategy
	missing := false
	for _, method := range []string{"Chaos", "Annul and add"} {
		var best Strategy
		for _, t := range trials {
			if t.method != method || t.hit <= 0 || t.hit >= 1 || !finite(t.hit) {
				continue
			}
			if !t.known || !finite(t.first) || !finite(t.repeat) || t.first <= 0 || t.repeat <= 0 {
				missing = true
				continue
			}
			count := 10.0
			if budget > 0 {
				count = 1 + math.Floor(math.Nextafter((budget-t.first)/t.repeat, math.Inf(1)))
				if count < 2 || !finite(count) {
					continue
				}
			}
			cost := t.first + (count-1)*t.repeat
			if !finite(cost) || budget > 0 && cost > math.Nextafter(budget, math.Inf(1)) {
				continue
			}
			logMiss := math.Log1p(-t.hit)
			chance := min(-math.Expm1(count*logMiss), math.Nextafter(1, 0))
			if chance < best.Chance || chance == best.Chance && cost >= best.Cost {
				continue
			}
			threshold := func(q float64) float64 {
				n := math.Ceil(math.Log1p(-q) / logMiss)
				return t.first + (n-1)*t.repeat
			}
			title := fmt.Sprintf("%s · up to %.0f rolls", method, count)
			if budget <= 0 {
				title = method + " · 10-roll example"
			}
			odds := fmt.Sprintf("%.4g%%", t.hit*100)
			if t.hit > .9999 {
				odds = ">99.99%"
			}
			detail := odds + " per roll on this item. Each retry uses the same method."
			if p50, p90 := threshold(.5), threshold(.9); finite(p50) && finite(p90) {
				detail += fmt.Sprintf(" For a 50%% chance allow %.4g div. For 90%% allow %.4g div.", p50, p90)
				if budget > 0 && p90 > budget+eps {
					detail += " Reaching 90% exceeds your budget."
				}
			}
			best = Strategy{Title: title, Steps: t.steps, Cost: cost, Chance: chance, Known: true, OddsKnown: true, Evidence: "Estimated", Detail: detail}
		}
		if mixed, ok := mixedRetries(trials, budget, method, best.Chance); ok {
			best = mixed
		}
		if best.Known {
			out = append(out, best)
		}
	}
	if missing && len(out) == 0 {
		out = append(out, Strategy{Title: "Same-item retries", Evidence: "Unsupported", Detail: "A currency or omen price is missing. The number of affordable rolls and total chance are unknown."})
	}
	return out
}
