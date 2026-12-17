package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pricerth/internal/craft"
)

type retryView struct {
	query, find string
	visible     bool
	steps       int
	generation  int
	cost        craft.Economics
	result      *craft.RetryPlan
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
	rows := []formRow{heading("Recover from misses"), hint("Try again on this item. Preserve Keep locks and matched tiers. An omen and its currency count as one action.")}
	var choices []formButton
	for _, n := range []int{6, 12, 24, 48} {
		choices = append(choices, formButton{count(n) + " actions", func() { vm.cancelJob(); v.steps = n; v.result = nil; vm.redraw() }, v.steps == n})
	}
	costs := func() (craft.Economics, error) {
		var e craft.Economics
		for x, raw := range map[*float64]string{&e.Initial: d.base, &e.Budget: d.budget} {
			if raw != "" {
				n, err := readAmount(raw)
				if err != nil {
					return e, err
				}
				*x = n
			}
		}
		return vm.limitTrialBudget(e)
	}
	rows = append(rows, buttons(choices...), hint("48 actions also considers two temporary misses at once. Larger searches can take longer."), buttons(button("Search recovery routes", func() {
		e, err := costs()
		if err != nil {
			d.problem = err.Error()
			vm.redraw()
			return
		}
		g, id, steps := t.goalsCopy(), t.generation, v.steps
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
			plan, err := p.ExploreTrials(ctx, g, budget, steps)
			return func() { v.result = &plan; v.cost = e; v.generation = id }, err
		})
	})))
	if v.result == nil || v.generation != t.generation {
		return rows
	}
	if e, err := costs(); err != nil || v.cost != e {
		return append(rows, warning("Costs changed. Search again to update the result."))
	}
	result := v.result
	rows = append(rows, hint(fmt.Sprintf("%d item states · up to %d actions · required goals only", result.States, result.Steps)))
	if result.Budget > 0 {
		rows = append(rows, fact("Available for crafting", vm.targetCost(result.Budget)))
	}
	if result.Message != "" {
		rows = append(rows, hint(result.Message))
	}
	if result.Limited {
		rows = append(rows, hint("Conservative estimate. Skipped branches count as misses."))
	}
	if result.Rounded {
		rows = append(rows, hint("Budgeted costs round up for the search."))
	}
	if len(result.Progress) > 1 {
		rows = append(rows, heading("When to stop retrying"), hint("Ordinary routes · each row replans from scratch at a different limit."))
		for _, pt := range result.Progress {
			first, _, _ := strings.Cut(pt.First, "\n")
			rows = append(rows, fact(plural(pt.Actions, "action", "actions")+" · "+targetOdds(pt.Chance), "Avg. "+vm.targetCost(pt.Average)), hint("Start with "+first))
		}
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
		rows = append(rows, fact("All goals on this copy", targetOdds(opt.Chance)), fact("Average spend", vm.targetCost(opt.Average)), fact("Reserve at most", vm.reserveCost(opt.Reserve)), fact("Finish on first action", targetOdds(opt.Immediate)))
		if opt.Stop > 1e-8 {
			rows = append(rows, fact("First roll ends attempt without success", targetOdds(opt.Stop)))
		}
		if opt.Trials != nil {
			rows = append(rows, heading("10,000 runs on one copy"), hint("Follows the chosen recovery after each roll. Spending includes the first item and runs that stop early."))
			rows = append(rows, vm.sampleRows(*opt.Trials, v.cost.Initial)...)
		}
		if opt == result.Ordinary && len(opt.Cases) > 0 {
			rows = append(rows, heading("What if I miss?"), field("First roll or removed modifier", &v.find, "e.g. resistance"), buttons(button("Find follow-up", func() { v.query = strings.ToLower(strings.TrimSpace(v.find)); vm.redraw() })))
			shown := 0
			for _, c := range opt.Cases {
				if !strings.Contains(strings.ToLower(c.Roll), v.query) {
					continue
				}
				rows = append(rows, heading(c.Roll), fact(c.Next, vm.targetCost(c.Cost)), fact("Chance to finish from here", targetOdds(c.Chance)), fact("Further reserve", vm.reserveCost(c.Reserve)))
				shown++
				if shown >= 4 {
					break
				}
			}
			if shown == 0 {
				rows = append(rows, hint("No matching continuation found. Recheck the item in Plan."))
			}
			rows = append(rows, hint("Shows up to four common outcomes with a continuation. Recheck actual tiers before spending."))
		} else if len(opt.Follow) > 0 {
			rows = append(rows, heading("Possible follow-ups"), hint("Each row shows one example. Check the actual item again before spending."))
			for _, f := range opt.Follow[:min(4, len(opt.Follow))] {
				rows = append(rows, hint(f.Example), fact("Then "+f.Action, vm.targetCost(f.Cost)))
			}
		}
	}
	if len(result.Alternatives) > 0 {
		rows = append(rows, heading("Separate estimates · Abyss options"))
		for _, step := range result.Alternatives[:min(4, len(result.Alternatives))] {
			rows = append(rows, heading(step.Title), fact("Estimated success", targetOdds(step.Chance)), fact("Reserve", vm.reserveCost(step.Cost)))
			for i, instruction := range step.Steps {
				rows = append(rows, hint(count(i+1)+". "+instruction))
			}
			rows = append(rows, warning(step.Detail))
		}
	}
	return rows
}
