package ui

import (
	"pricerth/internal/craft"
	"testing"
)

func TestFlexibleProjectRoundtrip(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Goals"
	vm.target.goals = []craft.Goal{{ID: "fire", Tier: 2}}
	l, r := vm.deskRows()
	for _, row := range l {
		if row.edit != nil {
			row.edit("26")
		}
	}
	pressForm(t, l, "Apply minimums")
	for _, row := range r {
		if row.edit != nil {
			row.edit("life")
		}
	}
	pressForm(t, r, "Search")
	_, r = vm.deskRows()
	pressForm(t, r, "One of")
	g := vm.target.goalsCopy()
	if len(g.Rules.Any) != 1 || g.Rules.Any[0].ID != "hp" || g.Rules.Minimum["fire"] != 26 {
		t.Fatal(g)
	}
	vm.savePlan()
	read, err := vm.sessions.store.List()
	if err != nil || len(read) != 1 {
		t.Fatal(vm.sessions.problem, err)
	}
	vm.loadGoals(read[0].Goals)
	vm.target.setIntent("fire", "")
	if vm.target.selectedCount() != 1 || vm.target.rules.Minimum["fire"] != 0 || read[0].Goals.Rules.Minimum["fire"] != 26 {
		t.Fatal("aliased constraints")
	}
	vm.target.reset()
	if vm.target.selectedCount() != 0 {
		t.Fatal("reset")
	}
}
