package ui

import (
	"pricerth/internal/price"
	"testing"
)

func TestCompareFinishesBranchAndBudget(t *testing.T) {
	vm := deskFixture(t)
	vm.target.keep = nil
	vm.res.Suggestions = &price.ListingPrices{Fair: 10}
	vm.craft = craftState{run: craftDone, advice: CraftAdvice{Finishes: []FinishPrice{
		{Name: "Corruption", Materials: "Vaal Orb", Cost: 1, Known: true, Second: "Architect's Orb", SecondCost: 2, SecondKnown: true},
		{Name: "Sanctification", Known: true, Cost: 2, Samples: 4, Values: []float64{6, 10, 14, 18}},
	}}}
	v := &vm.desk.risk.compare
	vm.compareFinishRows()
	v.good, v.miss, v.chance, v.survivor, v.survival = "20", "4", "25", "24", "50"
	left, _ := vm.compareFinishRows()
	pressForm(t, left, "Compare outcomes")
	if v.applied == nil {
		t.Fatal(vm.desk.problem)
	}
	o := v.applied.outcomes(vm.craft.advice.Finishes[0])
	if len(o) != 2 || o[0].gain != -3 || o[1].gain != 1.5 || o[1].destruction != .375 || o[1].reserve != 3 || o[1].average != 2.5 {
		t.Fatal(o)
	}
	_, right := vm.compareFinishRows()
	if !rowHas(right, "Double only on a miss · +1.5 div", "") || !rowHas(right, "Ahead after costs · 4 samples", "50.0%") {
		t.Fatal(right)
	}
	vm.desk.econ.Budget = 2
	_, right = vm.compareFinishRows()
	if !rowHas(right, "Above the remaining budget.", "") || !rowHas(right, "Sell now · +0 div", "") {
		t.Fatal(right)
	}
	vm.target.keep = []string{"locked"}
	_, right = vm.compareFinishRows()
	if rowHas(right, "Highest average", "") {
		t.Fatal(right)
	}
	v.survival = "120"
	if _, err := v.inputs(10); err == nil {
		t.Fatal("bad survival accepted")
	}
	v.survival = "0"
	v.discount = "50"
	s, err := v.inputs(10)
	if err != nil {
		t.Fatal(err)
	}
	if y := s.outcomes(vm.craft.advice.Finishes[1])[0]; y.middle != 6 || y.gain != -6 || y.ahead != 0 {
		t.Fatal(y)
	}
	vm.res = &price.Result{}
	vm.compareFinishRows()
	if v.applied != nil || v.chance != "" {
		t.Fatal("reused assumptions on another item")
	}
}
