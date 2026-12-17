package ui

import (
	"fmt"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

func TestInventoryFormsAcrossRestartAndStockWatch(t *testing.T) {
	vm := deskFixture(t)
	pressForm(t, vm.deskNav(), "Library")
	pressForm(t, vm.deskNav(), "Items")
	left, _ := vm.deskRows()
	pressForm(t, left, "Inventory & wealth")
	press := func(name string) { t.Helper(); left, _ := vm.deskRows(); pressForm(t, left, name) }
	press("Add currency or material")
	v := &vm.desk.inventory
	v.name, v.qty, v.unit, v.cost = "Exalted Orb", "1000", "0.1", "0.02"
	press("Save holding")
	if vm.desk.problem != "" {
		t.Fatal(vm.desk.problem)
	}
	r := craft.TargetRoute{Known: true, Chance: 1, Steps: []string{"Add a suffix"}, Supplies: []craft.Supply{{Currency: "Exalted Orb", Omen: "Omen of Test"}}}
	rows := vm.materialPlan(r)
	if !strings.Contains(fmt.Sprint(rows), "need 0 more") {
		t.Fatal(rows)
	}
	vm.desk.bench.shortfall = "1"
	pressForm(t, rows, "Watch missing materials")
	list, err := vm.sessions.store.Watches()
	if err != nil || len(list.Rules) != 1 || len(list.Rules[0].Basket) != 1 || list.Rules[0].Basket[0].Name != "Omen of Test" {
		t.Fatal(list, err)
	}
	home := HomeCheck()
	home.Options.ProjectDir = vm.sessions.store.Dir
	vm = home.model()
	vm.redraw = func() {}
	press("Inventory & wealth")
	v = &vm.desk.inventory
	v.edit(vm.desk.projects.library, vm.desk.projects.library.Owned[0])
	if v.qty != "1000" {
		t.Fatal(v.qty)
	}
	press("Cancel")
	right := func(label string) { t.Helper(); _, r := vm.deskRows(); pressForm(t, r, label) }
	right("Save value snapshot")
	right("Clear value snapshots…")
	right("Confirm removal")
	if len(vm.desk.projects.library.Wealth) > 0 || len(vm.desk.projects.library.Owned) != 1 {
		t.Fatal("cleanup scope")
	}
	v.edit(vm.desk.projects.library, vm.desk.projects.library.Owned[0])
	press("Record sale…")
	v.sold, v.received = "10", "1"
	press("Confirm sale")
	if vm.desk.projects.library.Stock("A", "Exalted Orb") != 990 {
		t.Fatal(vm.desk.problem)
	}
}

func TestCopilotSavesAndInvalidatesBranches(t *testing.T) {
	vm := deskFixture(t)
	vm.target.keep = []string{"es"}
	vm.savePlan()
	s := *vm.sessions.current
	if s.Horizon() != 48 {
		t.Fatal(s)
	}
	pressForm(t, vm.copilotControls(s), "24")
	vm.desk.bench.sell = "10"
	pressForm(t, vm.copilotControls(s), "Update copilot")
	s = *vm.sessions.current
	if s.Horizon() != 24 || s.SellAt != 10 {
		t.Fatal(s)
	}
	a := nextAction{name: "Add", price: 1, reserve: 2, chance: .6, follow: []craft.RetryFollow{{Example: "If you roll life", Action: "Remove", Cost: 1}}}
	s.Next, s.NextKnown, s.NextCost, s.Recipe = a.name, true, a.price, a.preview()
	if err := vm.sessions.store.Save(&s); err != nil {
		t.Fatal(err)
	}
	saved, err := vm.sessions.store.List()
	if err != nil || !strings.Contains(fmt.Sprint(recipeRows(saved[0])), "If you roll life") {
		t.Fatal(saved, err)
	}
	vm.res.Confidence = price.ConfidenceMedium
	vm.res.Suggestions = &price.ListingPrices{Sellers: 4, Quick: 11}
	if !strings.Contains(fmt.Sprint(vm.craftDecision(s, a)), "selling now") {
		t.Fatal("sale target ignored")
	}
	vm.res.Confidence = price.ConfidenceLow
	if strings.Contains(fmt.Sprint(vm.craftDecision(s, a)), "selling now") {
		t.Fatal("weak estimate")
	}
	if err = s.Confirm(vm.item, "Add", 1, true); err != nil || s.Recipe != nil || s.NextKnown {
		t.Fatal(s, err)
	}
	s.RecoverySteps = 49
	if vm.sessions.store.Save(&s) == nil {
		t.Fatal("unbounded horizon")
	}
}
