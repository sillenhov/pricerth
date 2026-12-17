package ui

import (
	"slices"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

func trialUIRoute() craft.TargetRoute {
	return craft.TargetRoute{Known: true, Chance: .4, Cost: 2.6, MaxCost: 5, Steps: []string{"Start", "Complete"}, StepCosts: []float64{1, 4},
		Forecast: []craft.StepForecast{{Success: .4, Branches: []craft.RollBranch{{Probability: .4, Next: 2}}}, {Finish: 1, Success: 1}}}
}

func TestTrialUIRouteAndSeed(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	vm.changePage("Compare")
	wait := jobQueue(vm)
	r := trialUIRoute()
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{r}}
	vm.desk.econ = craft.Economics{Budget: 7.5, Initial: .5, Replacement: 1, ReplacementKnown: true, Salvage: .5}
	_, right := vm.deskRows()
	pressForm(t, right, "Simulate budget")
	wait(t)
	left, right := vm.deskRows()
	v := vm.desk.tree.trials
	if v.result == nil || v.result.All.Peak != 7.5 || v.result.BudgetStops == 0 || !rowHas(right, "90% spent at most", vm.targetCost(7.5)) {
		t.Fatal("missing analysis", v.result, right)
	}
	saved := *v.result
	pressForm(t, left, "Run 10,000 trials")
	wait(t)
	if *v.result != saved || len(vm.target.path) != 0 || vm.target.chosenRoute != nil {
		t.Fatal("rerun changed sample or live plan")
	}
	pressForm(t, left, "One item")
	left, right = vm.deskRows()
	if len(right) != 1 || !strings.Contains(right[0].label, "Inputs changed") {
		t.Fatal("stale comparison", right)
	}
	pressForm(t, left, "Run 10,000 trials")
	wait(t)
	if v.result.MeanCopies != 1 || v.result.Successes >= saved.Successes || v.result.All.Peak != 5.5 {
		t.Fatal("single copy", v.result)
	}
	left, _ = vm.deskRows()
	pressForm(t, left, "Roll tree")
	left, _ = vm.deskRows()
	pressForm(t, left, "Simulate from step 1")
	wait(t)
	vm.target.generation++
	_, right = vm.deskRows()
	if len(right) != 0 {
		t.Fatal("simulation survived changed goals", right)
	}
}

func TestTrialUIRestrictions(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	vm.changePage("Compare")
	wait := jobQueue(vm)
	r := trialUIRoute()
	r.Estimated = true
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{r}}
	hasAction := func(rows []formRow) bool {
		for _, row := range rows {
			if slices.ContainsFunc(row.buttons, func(b formButton) bool { return b.label == "Simulate budget" }) {
				return true
			}
		}
		return false
	}
	_, right := vm.deskRows()
	if hasAction(right) {
		t.Fatal("estimated route offered in Protect tiers")
	}
	vm.desk.objective = craft.Potential
	vm.target.result.Partial = true
	_, right = vm.deskRows()
	if hasAction(right) {
		t.Fatal("partial route offered")
	}
	vm.target.result.Partial = false
	vm.sessions.current = &project.CraftSession{Budget: 7, History: []project.Entry{{Known: true, Cost: 2}}}
	_, right = vm.deskRows()
	pressForm(t, right, "Simulate budget")
	wait(t)
	left, right := vm.deskRows()
	if !rowHas(right, "Effective budget", vm.targetCost(5)) || !slices.ContainsFunc(right, func(r formRow) bool { return r.kind == "warning" && strings.Contains(r.label, "estimated") }) {
		t.Fatal("estimate warning or cap missing", right)
	}
	pressForm(t, left, "Up to 10")
	left, _ = vm.deskRows()
	pressForm(t, left, "Run 10,000 trials")
	if vm.desk.problem == "" {
		t.Fatal("unpriced replacements allowed")
	}
	vm.sessions.current.History[0].Known = false
	if _, err := vm.limitTrialBudget(craft.Economics{}); err == nil {
		t.Fatal("unknown spend")
	}
	if len(vm.sessions.current.History) != 1 {
		t.Fatal("recorded a simulated transaction")
	}
}

func TestTrialUIRecovery(t *testing.T) {
	vm := simulationFixture(t)
	vm.toggleWorkspace()
	vm.changePage("Compare")
	vm.target.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}}
	vm.desk.budget = "5"
	vm.desk.base = "1"
	wait := jobQueue(vm)
	left, _ := vm.deskRows()
	pressForm(t, left, "Recover from misses")
	_, right := vm.deskRows()
	pressForm(t, right, "Search recovery routes")
	wait(t)
	_, right = vm.deskRows()
	p := vm.desk.retries.result
	if p == nil || p.Ordinary == nil || p.Ordinary.Trials == nil {
		t.Fatal("missing adaptive simulation", p)
	}
	s := p.Ordinary.Trials
	if !rowHas(right, "Median spend", vm.targetCost(1+s.All.Median)) || s.All.Peak > 4 {
		t.Fatal("wrong purchase charge", right)
	}
}
