package ui

import (
	"pricerth/internal/craft"
	"strings"
	"testing"
)

func TestRehearsalLedgerAndConditionalPath(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	vm.target.goals = []craft.Goal{{ID: "fire"}}
	vm.sessions.budget = "12"
	vm.savePlan()
	s := vm.sessions.current
	if s == nil {
		t.Fatal(vm.sessions.problem)
	}
	r := craft.TargetRoute{Known: true, MaxCost: 10, Chance: .35, Steps: []string{"Upgrade", "Bonus", "Other"}, StepCosts: []float64{1, 2, 9}, Choices: [][]craft.TargetChoice{{{When: "roll life", Next: 2}, {When: "roll ES", Next: 3}}}, Forecast: []craft.StepForecast{
		{Success: .35, Finish: .1, Branches: []craft.RollBranch{{Condition: "If you roll life", Probability: .2, Next: 2}, {Probability: .3, Next: 3}}}, {Success: .5, Finish: .5}, {Success: .5, Finish: .5}}}
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{r}}
	vm.target.solving = false
	vm.sessions.guide = &nextAction{name: "Upgrade", price: 1, chance: .35, route: &r, reserve: 10, generation: vm.target.generation}
	for _, rows := range [][]formRow{vm.companionRows(), vm.guideRows()} {
		if !rowHas(rows, "Cost now", "1 div") || !rowHas(rows, "Maximum route cost", "10 div") {
			t.Fatal("different guidance")
		}
	}
	pressForm(t, vm.sessionRows(), "Rehearse hit or miss")
	_, right := vm.deskRows()
	pressForm(t, right, "Next · Bonus")
	_, right = vm.deskRows()
	pressForm(t, right, "Rehearse miss")
	left, right := vm.deskRows()
	if !rowHas(left, "1. Upgrade", vm.targetCost(1)) || !rowHas(right, "Would remain", "9 div") || len(s.History) > 0 || vm.sessions.current != s {
		t.Fatal(left, right)
	}
	pressForm(t, right, "Try a different outcome")
	_, right = vm.deskRows()
	pressForm(t, right, "Rehearse hit")
	if len(s.History) > 0 || len(vm.target.path) != 0 {
		t.Fatal("rehearsal changed real plan")
	}
	vm = simulationFixtureRecheck(t, vm)
	vm.sessions.editing = true
	vm.sessions.action = "Regal Orb"
	vm.sessions.cost = "1"
	rows := vm.sessionRows()
	pressForm(t, rows, "Confirm step")
	pressForm(t, rows, "Confirm step")
	if len(vm.sessions.current.History) != 1 {
		t.Fatal(vm.sessions.problem)
	}
}
func TestRehearsalNoSpendAdvice(t *testing.T) {
	vm := deskFixture(t)
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{{Steps: []string{"A"}}}}
	if !strings.Contains(vm.blockedReason(), "prices") {
		t.Fatal(vm.blockedReason())
	}
	for _, r := range exampleRows(&craft.OutcomeExample{First: "Orb"}) {
		if strings.HasPrefix(r.label, "1.") {
			t.Fatal("example looked actionable")
		}
	}
	vm.target.result.Partial = true
	if !strings.Contains(vm.blockedReason(), "progress") {
		t.Fatal(vm.blockedReason())
	}
}

func TestPlanBlockerAppearsOnce(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	s := &vm.target
	s.keep = []string{"es"}
	s.remove = []string{"lightning"}
	const message = "The available routes exceed your craft budget."
	s.result = craft.TargetResult{Message: message}
	if vm.planSummary() != message || vm.blockedReason() != message {
		t.Fatal(vm.planSummary(), vm.blockedReason())
	}
	for _, r := range vm.sessionRows() {
		if r.label == message || strings.Contains(r.label, "No protected route") {
			t.Fatal("misleading second verdict", r.label)
		}
	}
	vm.toggleWorkspace()
	if vm.planHeaderVisible() || vm.blockedReason() != message {
		t.Fatal("compact lost reason")
	}
}
