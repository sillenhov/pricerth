package ui

import (
	"pricerth/internal/craft"
	"testing"
)

func rowHas(rows []formRow, label, value string) bool {
	for _, r := range rows {
		if r.label == label && r.value == value {
			return true
		}
	}
	return false
}
func TestInspectBranchCosts(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	r := craft.TargetRoute{Known: true, Chance: .35, MaxCost: 10, Steps: []string{"Upgrade", "Bonus", "Other"}, StepCosts: []float64{1, 2, 9}, Forecast: []craft.StepForecast{
		{Success: .35, Finish: .1, Branches: []craft.RollBranch{{Condition: "If you roll life", Probability: .2, Next: 2}, {Probability: .3, Next: 3}}},
		{Success: .5, Finish: .5}, {Success: .5, Finish: .5}}}
	vm.inspectRoute(r)
	_, right := vm.deskRows()
	if !rowHas(right, "Stop after a miss", "40.0%") {
		t.Fatal(right)
	}
	pressForm(t, right, "Next · Other")
	left, right := vm.deskRows()
	if !rowHas(left, "Total after this step", vm.targetCost(10)) || !rowHas(left, "Chance of following this path", "30.0%") || !rowHas(right, "Finish on this roll", "50.0%") {
		t.Fatal(left, right)
	}
	pressForm(t, left, "Back one roll")
	_, right = vm.deskRows()
	pressForm(t, right, "Next · Bonus")
	left, _ = vm.deskRows()
	if !rowHas(left, "Total after this step", vm.targetCost(3)) || len(vm.target.path) != 0 {
		t.Fatal("sibling path counted")
	}
	vm.target.generation++
	_, right = vm.deskRows()
	if len(right) > 0 {
		t.Fatal("obsolete tree")
	}
}
