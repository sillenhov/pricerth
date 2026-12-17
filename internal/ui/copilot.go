package ui

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"pricerth/internal/craft"
)

// A copilot solve lives on the existing cancellable target worker. It owns
// its inputs until the UI accepts the matching generation and revision.
type copilotBackend struct {
	*craft.TargetPlanner
	goals    craft.GoalSet
	revision uint64
	project  string
	budget   float64
	advice   nextAction
}
type nextAction struct {
	name, why, follow      string
	price, reserve, chance float64
	generation             int
}

func (b *copilotBackend) SolveWith(ctx context.Context, _ []craft.Goal, _, _ []string) (craft.TargetResult, error) {
	result, err := b.SolveGoals(ctx, b.goals)
	if err != nil || result.Complete {
		return result, err
	}
	plan, err := b.Explore(ctx, b.goals, b.budget, 12)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	b.advice = pickAction(result, plan.Ordinary, b.budget)
	if err != nil && b.advice.name == "" {
		b.advice.why = err.Error()
	}
	return result, nil
}

func pickAction(res craft.TargetResult, retry *craft.RetryOption, budget float64) nextAction {
	a := nextAction{why: "No priced completion protects your locks and matched tiers within the remaining budget. Review goals or check the cost of buying instead."}
	for _, candidate := range res.Policies(craft.Safe, craft.Economics{Budget: budget}) {
		route := candidate.Route
		if len(route.Steps) == 0 || len(route.StepCosts) == 0 || route.StepCosts[0] <= 0 || route.StepCosts[0] > route.MaxCost+1e-10 {
			continue
		}
		name, detail, _ := strings.Cut(route.Steps[0], "\n")
		a = nextAction{name: name, price: route.StepCosts[0], reserve: route.MaxCost, chance: route.Chance, why: "Best priced chance on this item while preserving locks and matched tiers."}
		if strings.HasPrefix(detail, "Adds ") {
			a.follow = detail
		}
		break
	}
	if retry != nil && retry.Cost > 0 && retry.Reserve >= retry.Cost && (budget == 0 || retry.Reserve <= budget+1e-10) && retry.Chance > a.chance+1e-12*a.chance {
		name, detail, _ := strings.Cut(retry.Action, "\n")
		a = nextAction{name: name, price: retry.Cost, reserve: retry.Reserve, chance: retry.Chance, why: "The 12-action search found better odds by allowing recovery on this item.", follow: detail}
		if len(retry.Follow) > 0 {
			f := retry.Follow[0]
			a.follow = "Example · " + f.Example + " → " + f.Action
		}
		if retry.Stop > 1e-9 {
			a.why += " " + targetChance(retry.Stop) + " of first rolls end this attempt without success."
		}
	}
	return a
}

func (vm *viewModel) finishPlan(id int, planner TargetBackend, result craft.TargetResult, err error) bool {
	t, d := &vm.target, &vm.sessions
	if !t.finish(id, result, err) {
		return false
	}
	b, ok := planner.(*copilotBackend)
	s := d.current
	if !ok || s == nil || s.ID != b.project || s.Revision != b.revision || d.review || d.editing || err != nil || !vm.canSpend() || !reflect.DeepEqual(t.goalsCopy(), b.goals) {
		return true
	}
	a := b.advice
	a.generation = id
	if !result.Complete {
		d.guide = &a
	}
	// Store only the proposed action. No history entry or cost is posted
	// before the player confirms what actually happened on the next check.
	next := *s
	next.Next, next.NextCost, next.NextKnown = a.name, a.price, a.name != ""
	if next.Next != s.Next || next.NextCost != s.NextCost || next.NextKnown != s.NextKnown {
		if err := d.store.Save(&next); err != nil {
			d.problem = err.Error()
			d.guide = nil
			d.stale = true
			return true
		}
		d.current = &next
		vm.readSessions()
	}
	d.action, d.cost = next.Next, ""
	if next.NextKnown {
		d.cost = decimal(next.NextCost)
	}
	return true
}

func (vm *viewModel) guideActive() bool {
	d, t := &vm.sessions, &vm.target
	return d.current != nil && !d.review && !d.editing && !d.browse && !d.stale && d.guide != nil && d.guide.generation == t.generation && !t.solving && !t.result.Complete
}

func (vm *viewModel) guideRows() []formRow {
	d := &vm.sessions
	if d.current == nil || d.review || d.editing || d.stale {
		return nil
	}
	if d.current.Manual {
		return []formRow{buttons(button("Resume copilot", func() {
			s := *d.current
			s.Manual = false
			if vm.storeSession(s) {
				vm.solve()
			}
		}))}
	}
	if d.guide == nil || d.guide.generation != vm.target.generation {
		return nil
	}
	if d.browse {
		return []formRow{buttons(button("Back to copilot", func() { d.browse = false; vm.refresh() }))}
	}
	a := d.guide
	var rows []formRow
	if a.name == "" {
		rows = append(rows, warning("Stop here · no safe next step"), hint(a.why))
	} else {
		rows = append(rows, heading(fmt.Sprintf("Copilot · step %d", len(d.current.History)+1)), fact(a.name, vm.targetCost(a.price)), hint(a.why),
			fact("Finish on this item", targetOdds(a.chance)), fact("Reserve for the route", vm.targetCost(a.reserve)))
		if a.follow != "" {
			rows = append(rows, hint(a.follow))
		}
		rows = append(rows, hint("Use only this step. Check the item again and confirm the roll before continuing."))
	}
	return append(rows, buttons(button("Other routes", func() { d.browse = true; vm.refresh() })))
}
