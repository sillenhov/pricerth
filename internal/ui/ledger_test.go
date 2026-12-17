package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"testing"
)

func TestLedgerViews(t *testing.T) {
	vm := deskFixture(t)
	h := project.Holding{Name: "Test", Quantity: 2, League: "A"}
	lib, _ := (project.Library{}).SetHolding(h)
	if e := vm.sessions.store.SaveLibrary(&lib); e != nil {
		t.Fatal(e)
	}
	vm.openInventory(h)
	l, _ := vm.inventoryRows()
	pressForm(t, l, "Manage listing")
	l, _ = vm.inventoryRows()
	v := &vm.desk.inventory
	v.ask = "3"
	v.strategy = "Regal Orb"
	v.age = "50"
	pressForm(t, l, "Record asking price")
	l, _ = vm.inventoryRows()
	pressForm(t, l, "Price history and sale")
	l, r := vm.inventoryRows()
	if !rowHas(r, "Original per unit", sessionAmount(3)) {
		t.Fatal("missing history")
	}
	pressForm(t, l, "Record sale…")
	l, _ = vm.inventoryRows()
	v.received = "3"
	pressForm(t, l, "Confirm sale")
	x, e := vm.sessions.store.LoadLibrary()
	if e != nil || len(x.Sales) != 1 || x.Sales[0].Listing.Strategy != "Regal Orb" {
		t.Fatal(e)
	}
}
func TestInvestmentView(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	vm.changePage("Compare")
	run := jobQueue(vm)
	r := trialUIRoute()
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{r}}
	vm.desk.econ = craft.Economics{FinishedKnown: true, Finished: 12, Initial: 1}
	vm.startTrials(r)
	run(t)
	_, rows := vm.deskRows()
	if v := vm.desk.tree.trials; v.result == nil || !v.result.Business.Known || len(v.investment) != 1 {
		t.Fatal(v, vm.desk.problem)
	}
	pressForm(t, rows, "Risk")
	pressForm(t, rows, "Inspect this route")
}
