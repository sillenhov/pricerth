package ui

import (
	"pricerth/internal/project"
	"testing"
)

func TestProfitReordersRoutes(t *testing.T) {
	a := flip{action: "Pricey", item: candidate{cost: 1}, cost: 9, margin: 4, value: 14, recovered: .8}
	b := flip{action: "Small", item: candidate{cost: 1}, cost: 1, margin: 2, value: 4, recovered: .7}
	s := flipScan{alternatives: [][]flip{{a, b}}}
	stats := map[string]project.Performance{"Small": {Sales: 6, Realized: .5, Liquidity: project.Liquidity{Observed: 5, Within48: 4}}}
	for order, want := range map[string]string{"Margin": "Pricey", "Profit / div": "Small", "Lower risk": "Pricey", "48 h sales": "Small", "My sales": "Pricey"} {
		if got := s.rank(order, stats); len(got) != 1 || got[0].strategy() != want {
			t.Fatal(order, got)
		}
	}
}
func TestInvestmentControls(t *testing.T) {
	vm := deskFixture(t)
	vm.sessions.budget = "12"
	vm.savePlan()
	s := vm.sessions.current
	if s == nil {
		t.Fatal(vm.sessions.problem)
	}
	pressForm(t, vm.investmentControls(*s), "Link purchase and track profit")
	vm.desk.bench.purchase = "1"
	pressForm(t, vm.investmentControls(*s), "Confirm link")
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	vm.sessions.action = "Regal Orb"
	vm.sessions.cost = ""
	vm.confirmStep()
	if vm.sessions.problem != "" {
		t.Fatal(vm.sessions.problem)
	}
	vm.desk.bench.missing = "2"
	pressForm(t, vm.correctMissingCost(*vm.sessions.current), "Confirm cost for step 1")
	pressForm(t, vm.investmentControls(*vm.sessions.current), "Value, list or sell")
	v := &vm.desk.inventory
	if v.cost != "1" || v.stock.Paid != 3 {
		t.Fatal(v.cost, v.stock)
	}
	pressForm(t, vm.inventoryEditor(vm.desk.projects.library), "Record sale…")
	v.received = "8"
	pressForm(t, vm.inventoryEditor(vm.desk.projects.library), "Confirm sale")
	if vm.desk.problem != "" || vm.canSpend() {
		t.Fatal(vm.desk.problem)
	}
	lib, e := vm.sessions.store.LoadLibrary()
	if e != nil || len(lib.Sales) != 1 || lib.Sales[0].Spent != 3 || lib.Sales[0].Investment == nil {
		t.Fatal(e, lib)
	}
}
