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
	steps int
	*craft.TargetPlanner
	goals    craft.GoalSet
	revision uint64
	project  string
	budget   float64
	advice   nextAction
}
type nextAction struct {
	example                *craft.OutcomeExample
	limited                bool
	route                  *craft.TargetRoute
	name, why, detail      string
	follow                 []craft.RetryFollow
	price, reserve, chance float64
	generation             int
}

func (b *copilotBackend) SolveWith(ctx context.Context, _ []craft.Goal, _, _ []string) (craft.TargetResult, error) {
	result, err := b.SolveGoals(ctx, b.goals)
	if err != nil || result.Complete {
		return result, err
	}
	if b.steps == 0 {
		b.steps = 48
	}
	plan, err := b.Explore(ctx, b.goals, b.budget, b.steps)
	if ctx.Err() != nil {
		return result, ctx.Err()
	}
	b.advice = pickAction(result, plan.Ordinary, b.budget)
	if b.advice.name == "" && err == nil {
		b.advice.example = b.PreviewActions(ctx, b.goals)
	}
	b.advice.limited = plan.Limited || plan.Rounded || result.Partial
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
		a = nextAction{route: &route, name: name, price: route.StepCosts[0], reserve: route.MaxCost, chance: route.Chance, why: "Best chance found without risking your locks or matched tiers."}
		if strings.HasPrefix(detail, "Adds ") {
			a.detail = detail
		}
		if len(route.Choices) > 0 {
			for _, c := range route.Choices[0] {
				if c.Next < 2 || c.Next > len(route.Steps) || c.Next > len(route.StepCosts) {
					continue
				}
				step, _, _ := strings.Cut(route.Steps[c.Next-1], "\n")
				when := "After this step"
				if c.When != "" {
					when = "If you " + c.When
				}
				a.follow = append(a.follow, craft.RetryFollow{Example: when, Action: step, Cost: route.StepCosts[c.Next-1]})
			}
		}
		break
	}
	if retry != nil && retry.Cost > 0 && retry.Reserve >= retry.Cost && (budget == 0 || retry.Reserve <= budget+1e-10) && retry.Chance > a.chance+1e-12*a.chance {
		name, detail, _ := strings.Cut(retry.Action, "\n")
		a = nextAction{name: name, price: retry.Cost, reserve: retry.Reserve, chance: retry.Chance, why: "The recovery route has better odds within your limit on this item.", detail: detail, follow: retry.Follow}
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
	if vm.desk.items.preview || !ok || s == nil || s.ID != b.project || s.Revision != b.revision || d.review || d.editing || err != nil || !vm.canSpend() || !reflect.DeepEqual(t.goalsCopy(), b.goals) {
		return true
	}
	a := b.advice
	a.generation = id
	if !result.Complete {
		d.guide = &a
	}
	// Save advice separately. No history entry or cost is posted
	// before the player confirms what actually happened on the next check.
	next := *s
	next.Recipe = a.preview()
	next.Next, next.NextCost, next.NextKnown = a.name, a.price, a.name != ""
	if next.InitialEstimate == 0 && len(next.History) == 0 && a.route != nil {
		next.InitialEstimate = a.route.Cost
	}
	if !reflect.DeepEqual(next.Recipe, s.Recipe) || next.InitialEstimate != s.InitialEstimate || next.Next != s.Next || next.NextCost != s.NextCost || next.NextKnown != s.NextKnown {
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
		rows = append(rows, warning("Stop here · no priced protected step"), hint(a.why))
		rows = append(rows, exampleRows(a.example)...)
	} else {
		rows = append(rows, vm.craftDecision(*d.current, *a)...)
		if a.limited {
			rows = append(rows, hint("Bounded search · some paths or budget amounts were skipped."))
		}
		rows = append(rows, heading(fmt.Sprintf("Step %d · if continuing", len(d.current.History)+1)), fact(a.name, vm.targetCost(a.price)))
		if a.detail != "" {
			rows = append(rows, hint(a.detail))
		}
		reserve := vm.targetCost(a.reserve)
		if !strings.Contains(reserve, "div") && d.current.Budget > 0 {
			reserve += fmt.Sprintf(" · %.3g div", a.reserve)
		}
		rows = append(rows, hint(a.why), fact("Chance to finish on this item", targetOdds(a.chance)), fact("Maximum route cost", reserve),
			hint("Check the item again after this step. Confirm the result before continuing. Use Record miss if nothing changed."))
		if len(a.follow) > 0 {
			rows = append(rows, heading("Possible next steps · preview"))
			for _, f := range a.follow[:min(2, len(a.follow))] {
				next, _, _ := strings.Cut(f.Action, "\n")
				rows = append(rows, hint(f.Example), fact(next, vm.targetCost(f.Cost)))
			}
		}
	}
	return append(rows, buttons(button("Other routes", func() { d.browse = true; vm.refresh() })))
}
