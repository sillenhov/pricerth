package ui

import (
	"os"
	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"testing"
)

func TestOutcomesWorkspace(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Goals"
	run := jobQueue(vm)
	l, _ := vm.goalsRows()
	pressForm(t, l, "Plan from final stats")
	l, _ = vm.goalsRows()
	v := &vm.desk.flex.outcome
	*v.values["Lightning Resistance"] = "35"
	v.budget = "12"
	pressForm(t, l, "Find combinations")
	run(t)
	_, r := vm.goalsRows()
	if v.result == nil || len(v.result.Plans) == 0 || !v.result.Plans[0].Complete {
		t.Fatal(v.result, vm.desk.problem)
	}
	pressForm(t, r, "Review goals in Plan")
	if vm.desk.page != "Plan" || len(vm.target.keep) != 1 || vm.desk.econ.Budget != 12 {
		t.Fatal("missing Keep or budget")
	}
}

func TestOutcomesOfflineReview(t *testing.T) {
	vm := deskFixture(t)
	raw, err := os.ReadFile("../price/testdata/bramble_cloak.txt")
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	p, err := craft.NewTargetPlanner(t.Context(), craft.Inputs{Engine: eng, Item: it})
	if err != nil {
		t.Fatal(err)
	}
	vm.item, vm.res.Item = it, it
	vm.target = targetState{backend: p, mods: p.Mods()}
	vm.target.rules.FreeSuffixes = 1
	vm.desk.page = "Goals"
	run := jobQueue(vm)
	l, _ := vm.goalsRows()
	pressForm(t, l, "Plan from final stats")
	l, _ = vm.goalsRows()
	v := &vm.desk.flex.outcome
	*v.values["Energy Shield"] = "450"
	*v.values["Evasion Rating"] = "1400"
	*v.values[craft.ElementalTotal] = "80"
	v.budget = "30"
	pressForm(t, l, "Find combinations")
	run(t)
	_, r := vm.goalsRows()
	pressForm(t, r, "Review goals in Plan")
	goal := vm.target.goalsCopy()
	if vm.desk.page != "Plan" || len(goal.Keep) != 3 || len(goal.Rules.Minimum) != 2 || goal.Rules.FreeSuffixes != 1 || vm.target.outcomeBudget != 30 {
		t.Fatalf("lost goals in transfer: %+v", goal)
	}
}
