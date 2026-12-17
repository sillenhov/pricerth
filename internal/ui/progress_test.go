package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"testing"
)

func TestWorkbenchRestoreExactDraft(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.items.enabled = true
	vm.saveDraft()
	if list, e := vm.sessions.store.Items(); e != nil || len(list) > 0 {
		t.Fatal(e, list)
	}
	vm.target.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}}
	vm.desk.econ.Budget = 5
	vm.desk.open, vm.desk.page = true, "Progress"
	vm.saveDraft()
	list, e := vm.sessions.store.Items()
	if e != nil || len(list) != 1 || list[0].Draft == nil {
		t.Fatal(e, list, vm.desk.items.problem)
	}
	vm.target.reset()
	vm.desk.items = workbench{enabled: true, preview: true}
	vm.restoreSession()
	if v := vm.desk.items; len(vm.target.goals) != 1 || vm.target.goals[0].Tier != 1 || vm.desk.budget != "5" || v.entry.Page != "Progress" {
		t.Fatalf("missing goals: %s %v", v.problem, vm.target.goals)
	}
	vm.item.ItemLevel++
	vm.target.reset()
	vm.desk.items = workbench{enabled: true}
	vm.restoreSession()
	if len(vm.target.goals) != 0 {
		t.Fatal("transferred to different item")
	}
}

func TestProgressToWatchAndProject(t *testing.T) {
	vm := deskFixture(t)
	s := project.CraftSession{League: "A", Current: vm.item, InitialEstimate: 1}
	if e := vm.sessions.store.Save(&s); e != nil {
		t.Fatal(e)
	}
	vm.sessions.current = &s
	vm.desk.econ = craft.Economics{FinishedKnown: true, Finished: 5, Replacement: 1, ReplacementKnown: true}
	r := craft.TargetRoute{Steps: []string{"Regal Orb"}, Supplies: []craft.Supply{{Currency: "Regal Orb"}}, Known: true, Chance: .5, Cost: 1, MaxCost: 1}
	rows := vm.materialPlan(r)
	if !rowHas(rows, "Average to craft", "3 div") {
		t.Fatal(rows)
	}
	pressForm(t, rows, "Alert when average craft cost beats buying")
	list, e := vm.sessions.store.Watches()
	if e != nil || len(list.Rules) != 1 || list.Rules[0].ProjectID != s.ID || vm.desk.page != "Watch" {
		t.Fatal(e, list, vm.desk.problem)
	}
	home := HomeCheck()
	home.Options.ProjectDir = vm.sessions.store.Dir
	home.Options.AlertID = list.Sequence
	h := home.model()
	if h.desk.page != "Projects" || h.desk.projects.selected != s.ID {
		t.Fatal(h.desk.page)
	}
}

func TestHomeShowsLastItemAndUsesOpenWindow(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.items.enabled = true
	vm.desk.page, vm.desk.open = "Progress", true
	vm.saveDraft()
	if vm.desk.items.entry.ID == "" {
		t.Fatal(vm.desk.items.problem)
	}
	home := HomeCheck()
	home.Options.ProjectDir = vm.sessions.store.Dir
	h := home.model()
	var raised, reopened bool
	h.desk.items.open = func(x project.WorkItem) { reopened = x.ID == vm.desk.items.entry.ID }
	h.redraw = func() {}
	var group projectWindows
	group.join(h, func() {})
	group.join(vm, func() { raised = true })
	_, r := h.homeRows()
	pressForm(t, r, "Switch to open item")
	if !raised || reopened {
		t.Fatal("duplicate check")
	}
	vm.leave()
	_, r = h.homeRows()
	pressForm(t, r, "Reopen and reprice")
	if !reopened {
		t.Fatal("wrong draft")
	}
}
