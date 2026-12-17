package ui

import (
	"context"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func TestRiskThresholdAndUnknownOdds(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Decide"
	vm.Unit = price.UnitExalted
	vm.Rates = price.Rates{ExaltedPerDivine: 200}
	vm.targets = false // a corrupted item may have no planner
	wait := jobQueue(vm)
	called := 0
	vm.desk.risk.load = func(context.Context, *price.Result, func(CraftStatus)) CraftAdvice {
		called++
		return CraftAdvice{Finishes: []FinishPrice{{Name: "Double corruption", Cost: 2, Known: true}, {Name: "Unknown cost"}}}
	}
	left, _ := vm.deskRows()
	pressForm(t, left, "Risk calculator")
	left, _ = vm.deskRows()
	if called != 0 {
		t.Fatal("automatic cost lookup")
	}
	pressForm(t, left, "Load finishing costs")
	wait(t)
	v := &vm.desk.risk
	v.current, v.success, v.miss = "10", "24", "0"
	left, _ = vm.deskRows()
	pressForm(t, left, "Calculate break-even odds")
	_, right := vm.deskRows()
	if !rowHas(right, "Now", "10 div") || !rowHas(right, "Materials", "2 div") || !rowHas(right, "Success needed to break even", "50.0%") || !rowHas(right, "Material cost unknown. No break-even estimate.", "") || called != 1 {
		t.Fatal(right)
	}
	v.miss = "4"
	vm.applyScenario()
	if v.scenario.required(2) != .4 {
		t.Fatal("recovery counted on a hit")
	}
	v.success = "4"
	vm.applyScenario()
	if v.scenario != nil || vm.desk.problem == "" {
		t.Fatal("invalid values")
	}
}
func TestMarkOddsStaySeparate(t *testing.T) {
	vm := deskFixture(t)
	vm.target.result = craft.TargetResult{MarkTarget: "Dexterity", Marks: []craft.TargetMark{{Cost: 1, Known: true, Chance: .2, Name: "Mark"}}, Strategies: []craft.Strategy{{Title: "Essence", Evidence: "Reported", OddsKnown: true, Chance: 1}}}
	vm.res.Suggestions = &price.ListingPrices{Fair: 10}
	vm.desk.risk.success = "22"
	vm.applyScenario()
	left, right := vm.finishRows()
	if !rowHas(left, "Reported · Essence", "") || !rowHas(right, "Estimated chance of your goals", "20.0%") || !rowHas(right, "Success needed to break even", "50.0%") || rowHas(right, "Estimated chance of your goals", "100%") {
		t.Fatal(left, right)
	}
	if len(vm.target.routes()) != 0 {
		t.Fatal("permanent options leaked into plan")
	}
}

func TestFinishingAssumptionsNeverEnterPlan(t *testing.T) {
	vm := deskFixture(t)
	v := &vm.desk.risk
	v.current, v.success, v.miss, v.odds = "10", "24", "0", "25"
	vm.applyScenario()
	rows := vm.threshold(v.scenario, 2, true)
	if !rowHas(rows, "Loss on a miss", "12 div") || !rowHas(rows, "Average gain at your assumed odds", "-6 div") {
		t.Fatal(rows)
	}
	v.odds = "101"
	vm.applyScenario()
	if v.scenario != nil || vm.desk.problem == "" {
		t.Fatal("invalid assumption accepted")
	}
}
