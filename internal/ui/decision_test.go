package ui

import (
	"pricerth/internal/price"
	"pricerth/internal/project"
	"testing"
)

func TestDecisionKeepsSaleAndReplacementSeparate(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Decide"
	vm.desk.budget = "3"
	vm.desk.reverse.blank = "0.5"
	vm.desk.library.manual = []candidate{{name: "Matched tiara", item: vm.item, cost: 1.5}}
	vm.res.Basis = price.BasisBelow
	vm.res.Headline = price.Amount{Value: 2, Unit: price.UnitDivine}
	wait := jobQueue(vm)
	l, _ := vm.deskRows()
	if vm.desk.decision.result != nil {
		t.Fatal("automatic scan")
	}
	pressForm(t, l, "Compare my options")
	wait(t)
	s := vm.desk.decision.result
	if s.sale != 0 || s.scan.actions > 0 || len(s.starts) != 2 {
		t.Fatal("bound used as sale value or no starting items")
	}
	_, r := vm.deskRows()
	if !rowHas(r, "Matched tiara", vm.targetCost(1.5)) {
		t.Fatal(r)
	}
	pressForm(t, r, "View rebuild steps")
	if vm.desk.page != "Recreate" || vm.desk.reverse.selected != 1 || vm.desk.reverse.budget != 3 {
		t.Fatal("wrong rebuild")
	}
	vm.changePage("Decide")
	vm.desk.budget = "1"
	l, _ = vm.deskRows()
	if !rowHas(l, "The item or inputs changed. Compare again.", "") {
		t.Fatal("stale comparison")
	}
	vm.invalidateCandidates()
	if vm.desk.decision.result != nil {
		t.Fatal("old result survived")
	}
}
func TestDecisionLimitsAndRanking(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.budget = "10"
	vm.desk.decision.sale = "1.25"
	vm.sessions.current = &project.CraftSession{Budget: 2}
	in, err := vm.decisionInputs()
	if err != nil || in.sale != 1.25 || !in.manual || in.budget != 2 {
		t.Fatal(in, err)
	}
	vm.sessions.review = true
	if _, err := vm.decisionInputs(); err == nil {
		t.Fatal("session review bypass")
	}
	best := bestImprovement([]flip{
		{action: "larger", chance: .7, coverage: 1, cost: 1, value: 20, unchanged: 2},
		{action: "likely", chance: .9, coverage: 1, cost: 1, value: 4, unchanged: 2},
		{action: "loses", chance: 1, coverage: 1, cost: 1, value: 2.9, unchanged: 2},
		{action: "missing", chance: .75, coverage: .75, cost: 1, value: 40, unchanged: 2},
	})
	if best == nil || best.action != "likely" || best.margin-best.unchanged != 1 {
		t.Fatal(best)
	}
}
