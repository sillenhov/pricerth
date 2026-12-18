package ui

import (
	"fmt"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/price"
)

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
