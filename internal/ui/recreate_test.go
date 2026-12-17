package ui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestRecreateProject(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Recreate"
	wait := jobQueue(vm)
	path := filepath.Join(t.TempDir(), "candidate.txt")
	if err := os.WriteFile(path, []byte(vm.item.Raw), 0600); err != nil {
		t.Fatal(err)
	}
	vm.desk.library.input, vm.desk.library.ask = path, "1.5"
	vm.addCandidate()
	if len(vm.desk.library.manual) != 1 {
		t.Fatal(vm.desk.problem)
	}
	vm.desk.reverse.blank = "0.5"
	vm.desk.econ.Budget = 3
	l, _ := vm.deskRows()
	pressForm(t, l, "Compare starting items")
	wait(t)
	d := &vm.desk.reverse
	if len(d.plans) != 2 || !d.plans[0].proposal.Result.Complete || !d.plans[1].proposal.Found {
		t.Fatal("missing comparison")
	}
	d.selected = 1
	_, r := vm.deskRows()
	pressForm(t, r, "Save as paused project")
	ls, err := vm.sessions.store.List()
	if err != nil || len(ls) != 1 || ls[0].Budget != 2.5 || ls[0].Status != project.Paused || len(ls[0].Goals.Add) != 2 {
		t.Fatal(err, vm.desk.problem)
	}
}
func TestOnDemandCandidatesOnly(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Recreate"
	wait := jobQueue(vm)
	called := false
	vm.lookup = func(ctx context.Context, c []price.FilterChoice) *price.Result {
		called = true
		return &price.Result{League: vm.res.League, Compared: []price.Listing{{ID: "mine", Divine: 3, Item: &price.ItemSummary{}}, {ID: "other", Divine: 5, Item: &price.ItemSummary{}}}}
	}
	vm.res.OwnListing = &price.Listing{ID: "mine"}
	for i := 0; i < 5; i++ {
		vm.deskRows()
	}
	if called {
		t.Fatal("passive refresh triggered search")
	}
	vm.findCandidates()
	wait(t)
	if !called || len(vm.candidates()) != 1 || vm.candidates()[0].cost != 5 {
		t.Fatal("wrong candidates")
	}
}

func TestRecreateOwnedKeepsExactRoll(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.reverse.usePlan = true
	vm.desk.econ.Budget = 5
	vm.desk.reverse.blank = "1"
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	wait := jobQueue(vm)
	vm.recreate()
	wait(t)
	ps := vm.desk.reverse.plans
	if len(ps) != 2 || ps[0].input.item != vm.item || !ps[0].proposal.Result.Complete || ps[0].proposal.Goals.LockedRolls[vm.target.keep[0]] == "" || ps[0].input.cost != 0 {
		t.Fatalf("owned item %v", ps)
	}
	vm.desk.base = "5"
	vm.desk.econ.Initial = 5
	vm.desk.econ.Finished = 10
	vm.desk.econ.FinishedKnown = true
	rows := vm.stopRows(12, 2)
	if !rowHas(rows, "After base and materials", "5 div") || !rowHas(rows, "Consider stopping here", "") {
		t.Fatal(rows)
	}
}
