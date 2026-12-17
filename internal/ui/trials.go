package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"pricerth/internal/craft"
)

// Trial inputs stay separate from the selected route and tracked session.
type trialView struct {
	investment                                []craft.Investment
	resale, order                             string
	budget, base, replacement, recovery, seed string
	copies                                    int
	last                                      trialInputs
	result                                    *craft.TrialResult
}

type trialInputs struct {
	costs  craft.Economics
	copies int
	seed   uint64
}

func (vm *viewModel) limitTrialBudget(e craft.Economics) (craft.Economics, error) {
	if s := vm.sessions.current; s != nil && s.Budget > 0 {
		spent, known := s.Spent()
		if !known || spent >= s.Budget {
			return e, fmt.Errorf("Review the remaining project budget first.")
		}
		if e.Budget == 0 || s.Budget-spent < e.Budget {
			e.Budget = s.Budget - spent
		}
	}
	return e, nil
}

func (vm *viewModel) startTrials(r craft.TargetRoute) {
	d, t := &vm.desk, &vm.target
	if t.solving || !vm.canSpend() || t.result.Partial || t.result.Complete {
		return
	}
	e := d.econ
	v := &trialView{budget: decimal(e.Budget), base: decimal(e.Initial), recovery: decimal(e.Salvage), seed: "1", copies: 1}
	if e.FinishedKnown {
		v.resale = decimal(e.Finished)
	}
	if e.ReplacementKnown {
		v.replacement = decimal(e.Replacement)
		v.copies = 10
	}
	d.tree = branchView{route: &r, generation: t.generation, trials: v}
	d.retries.visible = false
	vm.runRouteTrials()
}

func (vm *viewModel) readTrials(v *trialView) (trialInputs, error) {
	e := craft.Economics{}
	type amount struct {
		value *float64
		raw   string
	}
	inputs := []amount{{&e.Initial, v.base}, {&e.Budget, v.budget}}
	if strings.TrimSpace(v.resale) != "" {
		e.FinishedKnown = true
		inputs = append(inputs, amount{&e.Finished, v.resale})
	}
	if v.copies > 1 {
		if strings.TrimSpace(v.replacement) == "" {
			return trialInputs{}, fmt.Errorf("Enter a price for a fresh copy or choose one item.")
		}
		e.ReplacementKnown = true
		inputs = append(inputs, amount{&e.Replacement, v.replacement})
	}
	if v.copies > 1 || e.FinishedKnown {
		inputs = append(inputs, amount{&e.Salvage, v.recovery})
	}
	for _, input := range inputs {
		if input.raw == "" {
			continue
		}
		n, err := readAmount(input.raw)
		if err != nil {
			return trialInputs{}, err
		}
		*input.value = n
	}
	seed, err := strconv.ParseUint(strings.TrimSpace(v.seed), 10, 64)
	if err != nil {
		return trialInputs{}, fmt.Errorf("Enter a whole number for the seed.")
	}
	e, err = vm.limitTrialBudget(e)
	return trialInputs{costs: e, copies: v.copies, seed: seed}, err
}

func (vm *viewModel) runRouteTrials() {
	vm.cancelJob()
	d, t := &vm.desk, &vm.target
	v := d.tree.trials
	if v == nil || d.tree.route == nil || d.tree.generation != t.generation || t.solving || !vm.canSpend() {
		return
	}
	key, err := vm.readTrials(v)
	if err != nil {
		d.problem = err.Error()
		vm.redraw()
		return
	}
	result, route := t.result, *d.tree.route
	v.result = nil
	v.investment = nil
	vm.runJob("Simulating 10,000 runs…", func(ctx context.Context) (func(), error) {
		stats, err := result.SimulateRoute(ctx, route, key.costs, key.copies, key.seed)
		var plans []craft.Investment
		if err == nil && key.costs.FinishedKnown {
			plans, _ = result.Investments(ctx, key.costs, key.copies, key.seed)
		}
		return func() { v.result = &stats; v.last = key; v.investment = plans }, err
	})
}

func (vm *viewModel) trialRows(left []formRow) ([]formRow, []formRow) {
	v, r := vm.desk.tree.trials, vm.desk.tree.route
	action, _, _ := strings.Cut(r.Steps[0], "\n")
	left = append(left, heading("Budget simulation"), callout(action), fact("All goals on one copy", targetOdds(r.Chance)),
		fact("Reserve for materials", vm.reserveCost(r.MaxCost)),
		hint("Amounts in divine. A zero budget removes the trial limit."),
		field("Budget in divine", &v.budget, "0 means no limit"), field("First item cost", &v.base, "0 if already owned"))
	var limits []formButton
	for _, n := range []int{1, 10, 100} {
		label := fmt.Sprintf("Up to %d", n)
		if n == 1 {
			label = "One item"
		}
		limits = append(limits, formButton{label, func() { vm.cancelJob(); vm.desk.problem = ""; v.copies = n; vm.redraw() }, v.copies == n})
	}
	left = append(left, heading("Copies per run"), buttons(limits...))
	if v.copies > 1 {
		left = append(left, field("Replacement item cost", &v.replacement, "Price for the same starting rolls"))
	}
	left = append(left, field("Resale per ordinary miss", &v.recovery, "0 if unknown"))
	left = append(left, field("Expected resale · div", &v.resale, "Optional, for profit comparison"))
	left = append(left, primary("Run 10,000 trials", vm.runRouteTrials))
	if v.copies > 1 {
		left = append(left, hint("An ordinary miss can start a fresh copy with identical starting rolls. Reserve the longest branch first. Only reached steps cost currency. Recovery credits never fund a new copy."))
	} else {
		left = append(left, hint("Each run follows the rolled branch. A miss without a follow-up stops the run. Use Recover from misses to try again on the same item."))
	}
	if r.Loss > 0 {
		left = append(left, warning("Losing a matched tier ends the whole run, even if another copy is affordable."))
	}
	left = append(left, field("Seed for repeatable rolls", &v.seed, "1"), hint("Simulations leave your project unchanged."))
	if v.result == nil {
		return left, []formRow{hint("This preview spends no currency and leaves the project unchanged.")}
	}
	if key, err := vm.readTrials(v); err != nil || key != v.last {
		return left, []formRow{warning("Inputs changed. Run again to update the results.")}
	}
	s, e := v.result, v.last.costs
	right := []formRow{heading(fmt.Sprintf("Last run · %s · seed %d", plural(v.copies, "copy", "copies")+" at most", s.Seed))}
	if e.ReplacementKnown {
		right = append(right, fact("Replacement per copy", vm.targetCost(e.Replacement)))
	}
	if s.Estimated {
		right = append(right, warning("The route uses estimated weights. More samples cannot verify those weights."))
	}
	if e.Budget > 0 {
		right = append(right, fact("Effective budget", vm.targetCost(e.Budget)))
		if project := vm.sessions.current; project != nil && project.Budget > 0 {
			right = append(right, hint("The remaining project balance caps this simulation."))
		}
	}
	if s.Business.Known {
		right = append(right, vm.businessRows(v, *s)...)
	}
	right = append(right, vm.sampleRows(*s, 0)...)
	if s.MeanCredit > 0 {
		right = append(right, fact("Average after recovery", vm.targetCost(max(0, s.All.Mean-s.MeanCredit))))
	}
	if s.Successes > 0 && s.Successes < craft.TrialCount {
		right = append(right, fact("Median on successful runs", vm.targetCost(s.Finished.Median)))
	}
	if s.Successes < craft.TrialCount {
		right = append(right, heading("Why runs failed"))
	}
	for _, stop := range []struct {
		name string
		n    int
	}{
		{"Missed on this item", s.Misses}, {"Lost a matched tier", s.Lost}, {"Next copy exceeds budget", s.BudgetStops}, {"Reached the copy limit", s.Capped},
	} {
		if stop.n > 0 {
			right = append(right, fact(stop.name, fmt.Sprintf("%s  ·  %s", count(stop.n), targetChance(float64(stop.n)/craft.TrialCount))))
		}
	}
	if s.Successes == craft.TrialCount {
		right = append(right, hint("Every sample met the goals. That does not guarantee success."))
	}
	if v.copies > 1 {
		right = append(right, fact("Average copies per run", fmt.Sprintf("%.2f", s.MeanCopies)))
		if e.Budget > 0 && r.MaxCost > r.Cost {
			right = append(right, hint("Compare budgets for the longest branch on every try. Here, a cheaper miss can leave enough for another item."))
		}
	}
	right = append(right, fact("Average actions per run", fmt.Sprintf("%.2f", s.MeanSteps)), hint("Stop after a real miss and recheck the changed item before spending more."), buttons(button("Explore recovery", vm.openRecovery)))
	return left, right
}

// Recovery trials are quoted in crafting-only units. Add the initial
// item price once when displaying those summaries.
func (vm *viewModel) sampleRows(s craft.TrialResult, base float64) []formRow {
	lo, hi := s.Interval()
	rows := []formRow{callout(fmt.Sprintf("Met all goals in %s of 10,000 runs · %s", count(s.Successes), targetChance(float64(s.Successes)/craft.TrialCount)))}
	if s.Successes == 0 {
		rows = append(rows, hint("No hits in this sample. Use the modeled odds above for rare outcomes."))
	}
	return append(rows, heading("Spending across all runs"), hint("Includes purchased items and failed attempts, before recovery credits."),
		fact("Median spend", vm.targetCost(base+s.All.Median)),
		fact("90% spent at most", vm.reserveCost(base+s.All.P90)),
		fact("Average spend", vm.targetCost(base+s.All.Mean)),
		fact("95% sampling interval", targetChance(lo)+" – "+targetChance(hi)),
		hint("This interval covers random sampling only. Prices and roll weights may change."))
}
