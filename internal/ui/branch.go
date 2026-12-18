package ui

import (
	"fmt"
	"strings"

	"pricerth/internal/craft"
)

// Keep hypothetical rolls separate from both the live plan and Copilot.
type branchView struct {
	end        string
	route      *craft.TargetRoute
	generation int
	path       []int
	trials     *trialView
}

func (vm *viewModel) inspectRoute(r craft.TargetRoute) {
	vm.desk.tree = branchView{route: &r, generation: vm.target.generation}
	vm.desk.retries.visible = false
	vm.desk.problem = ""
	vm.cancelJob()
	vm.changePage("Sandbox")
}
func (vm *viewModel) openCurrencyBench() {
	vm.desk.tree = branchView{}
	vm.cancelJob()
	vm.changePage("Sandbox")
}

func (vm *viewModel) rehearsalRows() ([]formRow, []formRow) {
	v := &vm.desk.tree
	bar := buttons(button("Currency bench", vm.openCurrencyBench), formButton{"Roll tree", func() { vm.inspectRoute(*v.route) }, v.trials == nil}, button("Compare routes", func() { vm.changePage("Compare") }))
	return vm.branchRows([]formRow{bar})
}

func (vm *viewModel) openRecovery() {
	vm.desk.tree = branchView{}
	vm.desk.retries.visible = true
	vm.cancelJob()
	vm.desk.problem = ""
	vm.redraw()
}
func rollAction(step string) string {
	if strings.HasPrefix(step, "Continue only if ") {
		_, step, _ = strings.Cut(step, "\n")
	}
	step, _, _ = strings.Cut(step, "\nIf you ")
	step, _, _ = strings.Cut(step, "\nGo to step ")
	return step
}
func (vm *viewModel) branchRows(left []formRow) ([]formRow, []formRow) {
	v := &vm.desk.tree
	r := v.route
	back := button("Open Plan", func() { vm.changePage("Plan") })
	if vm.target.solving || !vm.canSpend() || vm.target.generation != v.generation || vm.target.result.Partial || r == nil || len(r.Forecast) == 0 || len(r.Steps) != len(r.Forecast) {
		return append(left, hint("Select a complete route in Plan or Compare routes to explore its rolls."), buttons(back)), nil
	}
	if r.Estimated {
		left = append(left, warning("Estimated odds · this route uses unverified weights."))
	}
	if r.Loss > 0 {
		left = append(left, warning("Chance of losing a matched tier · "+targetOdds(r.Loss)))
	}
	if v.trials != nil {
		return vm.trialRows(left)
	}
	left = append(left, heading("Route on one item"), fact("Meet all goals", targetOdds(r.Chance)), fact("End without all goals", targetChance(max(0, 1-r.Chance))))
	known := r.Known && len(r.StepCosts) == len(r.Steps)
	if known {
		left = append(left, fact("Average spend", vm.targetCost(r.Cost)), fact("Most you could spend", vm.reserveCost(r.MaxCost)))
		left = append(left, buttons(button("Simulate from step 1", func() { vm.startTrials(*r) })))
	} else {
		left = append(left, warning("Some material prices are unavailable."))
	}
	left = append(left, heading("Your simulated path"))
	at, reach, spent := 0, 1.0, 0.0
	for n := 0; ; n++ {
		name := fmt.Sprintf("%d. %s", n+1, rollAction(r.Steps[at]))
		if known {
			spent += r.StepCosts[at]
			left = append(left, fact(name, vm.targetCost(r.StepCosts[at])))
		} else {
			left = append(left, hint(name))
		}
		if n == len(v.path) {
			break
		}
		b := r.Forecast[at].Branches[v.path[n]]
		label := b.Condition
		if label == "" {
			label = "Continue"
		}
		left = append(left, hint("↳ "+label+"  ·  "+targetChance(b.Probability)))
		reach *= b.Probability
		at = b.Next - 1
	}
	if known {
		left = append(left, fact("Total after this step", vm.targetCost(spent)))
	}
	if len(v.path) > 0 {
		left = append(left, fact("Chance of following this path", targetOdds(reach)),
			buttons(button("Back one roll", func() { v.end = ""; v.path = v.path[:len(v.path)-1]; vm.redraw() }), button("Start over", func() { v.end = ""; v.path = nil; vm.redraw() })))
	}
	left = append(left, buttons(back, button("Explore recovery", vm.openRecovery)), hint("Preview only. This does not change your plan or record spending. Costs exclude the base."))
	if v.end != "" {
		return left, vm.rehearseEnd(v.end, spent, known)
	}
	f := r.Forecast[at]
	right := []formRow{heading(fmt.Sprintf("Step %d · possible outcomes", len(v.path)+1)), callout(rollAction(r.Steps[at])), fact("Finish now or in later steps", targetOdds(f.Success))}
	miss := 1 - f.Finish - f.Loss
	for _, b := range f.Branches {
		miss -= b.Probability
	}
	if f.Finish > 0 {
		right = append(right, fact("Finish on this roll", targetOdds(f.Finish)))
	}
	if f.Loss > 0 {
		right = append(right, fact("Stop after losing a matched tier", targetOdds(min(1, f.Loss))))
	}
	if miss > 1e-9 {
		right = append(right, fact("Stop after a miss", targetOdds(miss)))
	}
	var exits []formButton
	for _, x := range []struct {
		name string
		p    float64
	}{{"Hit", f.Finish}, {"Miss", miss}, {"Tier loss", f.Loss}} {
		if x.p > 1e-9 {
			exits = append(exits, button("Rehearse "+strings.ToLower(x.name), func() { v.end = x.name; vm.redraw() }))
		}
	}
	if len(exits) > 0 {
		right = append(right, buttons(exits...))
	}
	if len(f.Branches) > 0 {
		right = append(right, heading("Choose a roll to follow"), hint("Odds here assume you reached this step. Follow only the outcome that matches your roll."))
		for i, b := range f.Branches {
			label := b.Condition
			if label == "" {
				label = "Continue"
			}
			dest := b.Next - 1
			if dest <= at || dest >= len(r.Steps) {
				right = append(right, warning("No reliable continuation for this branch."))
				continue
			}
			next, _, _ := strings.Cut(rollAction(r.Steps[dest]), "\n")
			right = append(right, fact(label, targetOdds(min(1, b.Probability))))
			preview := "Chance to finish after this roll · " + targetOdds(r.Forecast[dest].Success)
			if known {
				preview += "   ·   Next cost " + vm.targetCost(r.StepCosts[dest])
			}
			right = append(right, hint(preview), buttons(button("Next · "+next, func() { v.path = append(v.path, i); vm.redraw() })))
		}
	}
	if miss > 1e-9 || f.Loss > 0 {
		right = append(right, hint("On any other roll, stop. Check the changed item before trying a recovery."))
	}
	return left, right
}
