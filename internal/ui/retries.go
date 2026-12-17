package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pricerth/internal/craft"
)

type retryView struct {
	steps      int
	generation int
	cost       craft.Economics
	result     *craft.RetryPlan
}

func (vm *viewModel) retryRows() []formRow {
	d := &vm.desk
	t := &vm.target
	v := &d.retries
	p := vm.plannerForItem()
	if p == nil || !vm.canSpend() || t.selectedCount() == 0 || t.result.Complete || t.solving {
		return nil
	}
	if v.steps == 0 {
		v.steps = 12
	}
	rows := []formRow{heading("Recover from misses"), hint("Try again on this item. Protect Keep and matched tiers. Uses applied costs and the remaining project budget. One action includes any omen.")}
	var choices []formButton
	for _, n := range []int{6, 12, 24} {
		choices = append(choices, formButton{count(n) + " actions", func() { vm.cancelJob(); v.steps = n; v.result = nil; vm.redraw() }, v.steps == n})
	}
	rows = append(rows, buttons(choices...), buttons(button("Search recovery routes", func() {
		e, g, id, steps := d.econ, t.goalsCopy(), t.generation, v.steps
		budget := e.Budget
		if budget > 0 {
			budget -= e.Initial
			if budget <= 0 {
				d.problem = "No budget left after buying the item."
				vm.redraw()
				return
			}
		}
		v.result = nil
		vm.runJob("Comparing retries and temporary rolls…", func(ctx context.Context) (func(), error) {
			ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			plan, err := p.Explore(ctx, g, budget, steps)
			return func() { v.result = &plan; v.cost = e; v.generation = id }, err
		})
	})))
	if v.result == nil || v.generation != t.generation || v.cost != d.econ {
		return rows
	}
	result := v.result
	rows = append(rows, hint(fmt.Sprintf("%d item states · up to %d actions · required goals only", result.States, result.Steps)))
	if result.Budget > 0 {
		rows = append(rows, fact("Available for crafting", vm.targetCost(result.Budget)))
	}
	if result.Message != "" {
		rows = append(rows, hint(result.Message))
	}
	if result.Limited || result.Rounded {
		rows = append(rows, hint("Conservative estimate. Skipped branches count as misses. Budgeted costs round up for the search."))
	}
	for _, opt := range []*craft.RetryOption{result.Ordinary, result.Bench} {
		if opt == nil {
			continue
		}
		if opt == result.Bench {
			rows = append(rows, warning("Separate estimate · permanent reforge even on a miss. Bench weights are unknown."))
		} else {
			rows = append(rows, heading("Ordinary route"))
		}
		first, details, _ := strings.Cut(opt.Action, "\n")
		rows = append(rows, fact(first, vm.targetCost(opt.Cost)))
		if details != "" {
			rows = append(rows, hint(details))
		}
		rows = append(rows, fact("All goals on this copy", targetOdds(opt.Chance)), fact("Average spend", vm.targetCost(opt.Average)), fact("Reserve at most", vm.targetCost(opt.Reserve)), fact("Finish on first action", targetOdds(opt.Immediate)))
		if opt.Stop > 1e-8 {
			rows = append(rows, fact("First roll ends attempt without success", targetOdds(opt.Stop)))
		}
		if len(opt.Follow) > 0 {
			rows = append(rows, heading("Possible follow-ups"), hint("Each row shows one example. Check the actual item again before spending."))
			for _, f := range opt.Follow[:min(4, len(opt.Follow))] {
				rows = append(rows, hint(f.Example), fact("Then "+f.Action, vm.targetCost(f.Cost)))
			}
		}
	}
	return rows
}
