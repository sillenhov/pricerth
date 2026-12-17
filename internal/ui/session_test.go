package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"testing"
)

func TestSessionRecheck(t *testing.T) {
	dir := t.TempDir()
	newVM := func(life float64) *viewModel {
		it := &parser.Item{Class: "Helmets", BaseType: "Steel Cap", Name: "Storm", Rarity: parser.RarityRare, ItemLevel: 80, Advanced: true, Properties: map[string]float64{"Energy Shield": life}}
		vm := newViewModel(it, "A")
		vm.targets = true
		vm.crafts = true
		vm.applyFinal(&price.Result{Item: it, League: "A"})
		vm.setupSessions(Options{ProjectDir: dir, TargetBudget: 2})
		vm.solve = func() {}
		vm.refresh = func() {}
		vm.target = *targetFixture()
		return vm
	}
	first := newVM(120)
	first.target.keep = []string{"es"}
	first.target.goals = []craft.Goal{{ID: "fire"}}
	first.target.result.Routes = []craft.TargetRoute{{Steps: []string{"Exalted Orb"}, Known: true, StepCosts: []float64{1}}}
	first.savePlan()
	if first.sessions.current == nil {
		t.Fatal(first.sessions.problem)
	}
	next := newVM(142)
	if !next.autoPlan() {
		t.Fatal("did not resume")
	}
	next.restoreSession()
	if !next.sessions.review || next.canSpend() || next.sessions.cost != "1" || next.sessions.action != "Exalted Orb" {
		t.Fatal("did not require confirmation", next.sessions)
	}
	next.sessions.cost = "-2"
	next.confirmStep()
	if next.sessions.problem == "" || len(next.sessions.current.History) > 0 {
		t.Fatal("invalid expense")
	}
	next.sessions.cost = "2"
	next.confirmStep()
	again := newVM(142)
	again.restoreSession()
	if again.sessions.review || again.canSpend() || len(again.sessions.current.History) != 1 {
		t.Fatal("double charge or overspend", again.sessions)
	}
	for _, r := range again.sessionRows() {
		for _, b := range r.buttons {
			if b.label == "Save next step" {
				t.Fatal("offered overspend")
			}
		}
		if r.label == "Confirmed spend · 1 step" && r.value != "2 div" {
			t.Fatal(r.value)
		}
	}
	again.sessions.budget = "4"
	again.savePlan()
	if !again.canSpend() {
		t.Fatal("budget", again.sessions.problem)
	}
	for i := range again.target.mods {
		if again.target.mods[i].ID == "es" {
			again.target.mods[i].CurrentText = "70% increased Energy Shield"
		}
	}
	if again.canSpend() {
		t.Fatal("changed lock")
	}
	wrong := newVM(142)
	wrong.item.ItemLevel++
	if wrong.autoPlan() {
		t.Fatal("accepted other base")
	}
}
