package ui

import (
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestSavedNextStepUsesRemainingBudget(t *testing.T) {
	vm := deskFixture(t)
	vm.sessions.budget = "4"
	vm.savePlan()
	s := vm.sessions.current
	s.History = []project.Entry{{Known: true, Cost: 2}}
	vm.target.result.Routes = []craft.TargetRoute{{
		Steps: []string{"First", "Second"}, StepCosts: []float64{1, 2}, Known: true, MaxCost: 3,
	}}
	vm.savePlan()
	if s = vm.sessions.current; s.Next != "" || s.NextKnown {
		t.Fatal("prefilled a route whose longest branch cannot fit")
	}
	vm.sessions.budget = "5"
	vm.savePlan()
	if s = vm.sessions.current; s.Next != "First" || !s.NextKnown || s.NextCost != 1 {
		t.Fatal("did not save affordable next step")
	}
}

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

func TestSiblingProjectChangePausesPreviousCheck(t *testing.T) {
	original := deskFixture(t)
	original.target.keep = []string{"es"}
	original.savePlan()
	if original.sessions.current == nil {
		t.Fatal(original.sessions.problem)
	}
	other := deskFixture(t)
	other.setupSessions(Options{ProjectDir: original.sessions.store.Dir})
	other.attachSession(*original.sessions.current)
	var g projectWindows
	shown := false
	g.join(original, func() {})
	g.join(other, func() { shown = true })
	original.target.result.Routes = []craft.TargetRoute{trialUIRoute()}
	other.sessions.budget = "12"
	other.savePlan()
	if !original.sessions.stale || original.canSpend() || len(original.target.routes()) != 0 {
		t.Fatal("obsolete advice can spend")
	}
	if !other.canSpend() {
		t.Fatal("current check invalidated")
	}
	pressForm(t, original.sessionRows(), "Show updated plan")
	if !shown {
		t.Fatal("latest plan not shown")
	}
	other.leave()
	if original.currentProjectWindow() != nil {
		t.Fatal("closed window retained")
	}
}

func TestDifferentItemLeavesTrackedProjectActive(t *testing.T) {
	vm := deskFixture(t)
	vm.target.keep = []string{"es"}
	vm.savePlan()
	item := vm.sessions.current
	if item == nil {
		t.Fatal(vm.sessions.problem)
	}
	vm = simulationFixtureRecheck(t, vm)
	vm.sessions.review = true
	pressForm(t, vm.sessionRows(), "Different item")
	list, err := vm.sessions.store.List()
	if err != nil || len(list) != 1 || list[0].Revision != item.Revision || list[0].Status != project.Active || vm.sessions.current != nil || vm.target.selectedCount() != 0 {
		t.Fatal("project changed on rejection", err)
	}
}

func simulationFixtureRecheck(t *testing.T, previous *viewModel) *viewModel {
	t.Helper()
	next := deskFixture(t)
	it := *previous.item
	next.item = &it
	next.res.Item = &it
	next.target.backend = previous.target.backend
	next.target.mods = previous.target.mods
	next.sessions = sessionState{}
	next.setupSessions(Options{ProjectDir: previous.sessions.store.Dir})
	next.restoreSession()
	if next.sessions.current == nil || !next.sessions.checked {
		t.Fatal("check did not resume the saved craft")
	}
	return next
}

func TestSessionOneFreshCheckPerSpend(t *testing.T) {
	vm := deskFixture(t)
	vm.target.goals = []craft.Goal{{ID: "fire"}}
	vm.sessions.budget = "12"
	vm.savePlan()
	vm.restoreSession()
	if vm.sessions.checked {
		t.Fatal("saving and reopening on the same check should not authorize spending")
	}
	checked := simulationFixtureRecheck(t, vm)
	checked.sessions.editing = true
	checked.sessions.action = "Regal Orb"
	checked.sessions.cost = "1"
	checked.confirmStep()
	if len(checked.sessions.current.History) != 1 {
		t.Fatal(checked.sessions.problem)
	}
	checked.restoreSession()
	checked.sessions.editing = true
	checked.confirmStep()
	if len(checked.sessions.current.History) != 1 || checked.sessions.problem == "" {
		t.Fatal("recorded twice from one check")
	}
}
