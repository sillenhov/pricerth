package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/project"
	"testing"
)

func TestCompanionFollows(t *testing.T) {
	vm := simulationFixture(t)
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	vm.target.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}}
	vm.savePlan()
	s := vm.sessions.current
	if s == nil {
		t.Fatal(vm.sessions.problem)
	}
	vm.followCraft(s.ID)
	if !vm.companionOpen() || !vm.pinned {
		t.Fatal("not pinned")
	}
	s.RecoverySteps = 96
	if !vm.storeSession(*s) {
		t.Fatal(vm.sessions.problem)
	}
	b := vm.sessionPlanner().(*copilotBackend)
	if b.steps != 96 {
		t.Fatal(b.steps)
	}
	vm.sessions.current = nil
	vm.desk.open = false
	vm.sessions.list = []project.CraftSession{*s}
	vm.restoreSession()
	if !vm.companionOpen() {
		t.Fatal("lost follow")
	}
	rows, _ := vm.deskRows()
	pressForm(t, rows, "Previous steps")
	if !vm.sessions.history {
		t.Fatal("no history")
	}
	pressForm(t, vm.deskNav(), "Stop following")
	if vm.companionOpen() || vm.desk.prefs.Companion != "" {
		t.Fatal("not stopped")
	}
}
