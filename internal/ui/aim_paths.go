package ui

import (
	"context"
	"fmt"
	"pricerth/internal/character"
	"pricerth/internal/craft"
	"pricerth/internal/price"
	"slices"
	"strings"
)

type aimSample struct {
	kind   string
	item   candidate
	impact string
}
type aimPaths struct {
	path                      *craft.RouteExample
	index                     int
	samples                   []aimSample
	reserve, chance, recovery float64
	notice                    string
}

func (r *aimReport) addRoute(ctx context.Context, p *craft.TargetPlanner, g craft.GoalSet, route craft.TargetRoute, cap float64) error {
	v := &r.paths
	if route.Estimated || !route.Known || route.Loss > 0 {
		v.notice = "Selected route excluded. It needs verified odds, full costs and protected tiers."
		return nil
	}
	if cap > 0 && route.MaxCost > cap+1e-9 {
		v.notice = "Selected route exceeds the available reserve."
		return nil
	}
	examples, err := p.Examples(ctx, g, route)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		v.notice = "This route cannot be replayed from the current item."
		return nil
	}
	v.chance, v.reserve = route.Chance, route.MaxCost
	vm := viewModel{item: r.source.Item}
	for _, ex := range []*craft.RouteExample{examples.Hit, examples.Miss} {
		if ex == nil {
			continue
		}
		c, e := vm.scenarioCandidate(simulationFrame{state: craft.CraftState{Item: ex.Item}, depth: len(ex.Steps), paid: ex.Paid})
		if e != nil {
			continue
		}
		kind := "Example miss"
		if ex == examples.Hit {
			kind = "Example success"
			v.path, v.index = ex, len(r.entries)
			c.name = fmt.Sprintf("Plan · %d steps on this item", len(ex.Steps))
			c.cost = route.MaxCost
			r.entries = append(r.entries, c)
		} else if cap <= 0 || cap > ex.Paid {
			// Re-solve on the example miss only. Do not assign a recovery cost
			// from the original item to an unknown future roll.
			if next, e := p.ForItem(ctx, ex.Item); e == nil {
				g.Remove = slices.Clone(g.Remove)
				for _, m := range next.Mods() {
					if !m.Current && slices.Contains(g.Remove, m.ID) {
						g.Remove = slices.DeleteFunc(g.Remove, func(id string) bool { return id == m.ID })
						g.Rules.Avoid = append(slices.Clone(g.Rules.Avoid), m.ID)
					}
				}
				remain := max(0, cap-ex.Paid)
				if res, e := next.WithBudget(remain).SolveGoals(ctx, g); e == nil && !res.Partial {
					if safe := res.Policies(craft.Safe, craft.Economics{Budget: remain}); len(safe) > 0 {
						v.recovery = safe[0].Route.MaxCost
						kind = "Recoverable example miss"
					}
				}
			}
		}
		example := c
		example.cost = ex.Paid
		v.samples = append(v.samples, aimSample{kind: kind, item: example})
	}
	if v.path == nil {
		v.notice = "No complete example could be reconstructed. This route stays out of the ranking."
	}
	if examples.Limited {
		r.limited = true
	}
	return ctx.Err()
}
func (r *aimReport) checkSamples(ctx context.Context, goals character.BuildGoals, builds []string, limits buildLimits, calc func(context.Context, string, []character.Replacement) (character.Performance, error)) error {
	for i, s := range r.paths.samples {
		text := "No supported unprotected slot"
		for _, slot := range character.Slots(s.item.item.Class) {
			if r.held[slot] {
				continue
			}
			before, after := r.profile.Totals(), r.profile.Swap(slot, character.Equipped(s.item.item)).Totals()
			perf := character.Performance{Shared: map[string]character.Change{}}
			for k := range goals {
				perf.Shared[k] = character.Change{Label: k, Before: before[k], After: after[k]}
			}
			impact, ok := goals.Measure(perf)
			if r.build {
				ok = false
				for j, b := range builds {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					raw := swapText(s.item)
					if raw == "" {
						break
					}
					p, e := calc(ctx, b, []character.Replacement{{Slot: slot, Raw: raw}})
					m, valid := goals.Measure(p)
					if e != nil || !valid || len(limits.problems(p)) > 0 {
						ok = false
						break
					}
					if j == 0 || m.Gain < impact.Gain {
						impact = m
					}
					ok = true
				}
			}
			if !ok {
				text = "Unknown or violates a protected minimum"
				continue
			}
			text = fmt.Sprintf("%s · %+.1f%% of the gap", slot, 100*impact.Gain)
			break
		}
		r.paths.samples[i].impact = text
	}
	return ctx.Err()
}

func (vm *viewModel) aimPathRows(v aimPaths) []formRow {
	var rows []formRow
	if v.notice != "" {
		rows = append(rows, warning(v.notice))
	}
	if v.path != nil {
		rows = append(rows, heading("Selected plan · one starting item"), fact("All successful branches", targetOdds(v.chance)), fact("Maximum reserve", vm.reserveCost(v.reserve)), fact("This tier sequence only", targetOdds(v.path.Probability)), hint("Ranking uses just this sequence and stops on a different roll. Other branches and retries are excluded."))
		for i, s := range v.path.Steps {
			rows = append(rows, hint(count(i+1)+". "+strings.ReplaceAll(s, "\n", " ")))
		}
		rows = append(rows, buttons(button("Review goals in Plan", func() { vm.goPanel("Plan") }), button("Rehearse branches", func() {
			if r := vm.currentRoute(); r != nil {
				vm.inspectRoute(*r)
			}
		})))
	}
	for _, s := range v.samples {
		rows = append(rows, fact(s.kind, sessionAmount(s.item.cost)), hint(s.impact))
		if s.kind == "Recoverable example miss" {
			rows = append(rows, fact("Additional recovery reserve", vm.reserveCost(v.recovery)), hint("Recheck the actual item first."))
		}
		if s.kind == "Example miss" {
			rows = append(rows, warning("Stop here. No priced protected recovery was verified."))
		}
		if s.kind == "Sandbox" {
			rows = append(rows, hint("Illustration only. Unknown odds exclude this outcome from ranking."))
		}
	}
	return rows
}
func (vm *viewModel) reviewOffer(c candidate) *price.OfferRule {
	if c.crafted || c.cost <= 0 {
		return nil
	}
	if c.offer != nil && vm.item != nil {
		return price.UpgradeRule(vm.item.Class, c.offer.Item)
	}
	if vm.summarize != nil && c.item != nil {
		return price.UpgradeRule(c.item.Class, vm.summarize(c.item))
	}
	return nil
}

func (vm *viewModel) aimChecklist() ([]formRow, bool) {
	v, h := &vm.desk.aim, vm.characterView()
	entries := vm.candidates()
	ready := true
	rows := []formRow{heading("Comparison setup"), fact("Equipped items", count(len(h.profile.Items))), fact("Offers and owned alternatives", count(len(entries)))}
	if v.build && character.EngineAvailable() && h.imported != "" {
		rows = append(rows, hint("Local PoB2 and build ready."))
	}
	if len(h.profile.Items) == 0 {
		rows = append(rows, hint("No equipment entered. Empty slots contribute zero in equipment mode."))
	}
	if v.build {
		if !character.EngineAvailable() || h.imported == "" {
			rows = append(rows, warning("Import a build and enable local PoB2 for full totals."))
			ready = false
		}
		if len(v.goals) == 0 {
			rows = append(rows, hint("Choose a target for your build."))
			ready = false
		}
	} else if len(h.profile.Goals) == 0 {
		rows = append(rows, hint("Add an equipment goal in Character."))
		ready = false
	}
	if len(entries) == 0 && !v.include && vm.desk.deals.scenario == nil {
		rows = append(rows, hint("Add a candidate, check offers or include crafts."))
		ready = false
	}
	if v.include && (vm.plannerForItem() == nil || !vm.canSpend() || vm.desk.items.preview) {
		rows = append(rows, warning("Review the current item and Keep locks before including crafts."))
		ready = false
	}
	return rows, ready
}
