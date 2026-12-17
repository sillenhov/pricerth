package ui

import "testing"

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
