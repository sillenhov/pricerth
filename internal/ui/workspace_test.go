package ui

import (
	"context"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"testing"
	"time"
)

func deskFixture(t *testing.T) *viewModel {
	t.Helper()
	it := &parser.Item{Class: "Helmets", BaseType: "Steel Cap", Rarity: parser.RarityRare}
	vm := newViewModel(it, "A")
	vm.targets, vm.crafts = true, true
	vm.setupSessions(Options{ProjectDir: t.TempDir()})
	vm.applyFinal(&price.Result{Item: it, League: "A"})
	vm.redraw = func() {}
	vm.solve = func() {}
	vm.refresh = func() {}
	vm.workCtx = context.Background()
	vm.target = *targetFixture()
	return vm
}
func pressForm(t *testing.T, rows []formRow, label string) {
	t.Helper()
	for _, r := range rows {
		for _, b := range r.buttons {
			if b.label == label {
				b.action()
				return
			}
		}
	}
	t.Fatal("missing", label)
}
func TestWorkspaceRetainsPlan(t *testing.T) {
	vm := deskFixture(t)
	vm.Panel = panelTargets
	vm.target.keep = []string{"es"}
	vm.toggleWorkspace()
	if !vm.desk.open || !vm.pinned || vm.desk.page != "Plan" {
		t.Fatal("opening")
	}
	pressForm(t, vm.deskNav(), "Settings")
	l, _ := vm.deskRows()
	pressForm(t, l, "Display")
	_, r := vm.deskRows()
	pressForm(t, r, "Large text")
	opts := Options{ProjectDir: vm.sessions.store.Dir}
	other := deskFixture(t)
	other.setupSessions(opts)
	if !other.desk.prefs.Large {
		t.Fatal("settings")
	}
	vm.toggleWorkspace()
	if vm.pinned || vm.Panel != panelTargets || vm.target.keep[0] != "es" {
		t.Fatal("lost original panel")
	}
}
func TestWorkspaceCompareSelection(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	vm.target.result.Routes = []craft.TargetRoute{{Steps: []string{"A"}, Cost: 1, MaxCost: 1, Chance: .1, Known: true}, {Steps: []string{"B"}, Cost: 3, MaxCost: 3, Chance: .4, Known: true}}
	vm.changePage("Compare")
	_, right := vm.deskRows()
	pressForm(t, right, "View these steps")
	if vm.target.routes()[0].Chance != .4 || vm.target.result.Routes[0].Chance != .1 || vm.desk.page != "Plan" {
		t.Fatal("order")
	}
	vm.target.startOver()
	if vm.target.chosenRoute != nil {
		t.Fatal("stale comparison")
	}
}
func TestWorkspaceDiscardsStaleJob(t *testing.T) {
	vm := deskFixture(t)
	q := make(chan func(), 1)
	vm.post = func(f func()) { q <- f }
	applied := false
	vm.runJob("test", func(context.Context) (func(), error) { return func() { applied = true }, nil })
	vm.cancelJob()
	select {
	case f := <-q:
		f()
	case <-time.After(time.Second):
		t.Fatal("missing callback")
	}
	if applied {
		t.Fatal("stale work applied")
	}
}

func TestOneItemComparisonAndRecovery(t *testing.T) {
	vm := simulationFixture(t)
	vm.toggleWorkspace()
	vm.changePage("Compare")
	vm.target.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}}
	vm.target.result.Routes = []craft.TargetRoute{{Steps: []string{"Try once"}, Cost: .5, MaxCost: 1, Chance: .1, Known: true}}
	left, right := vm.deskRows()
	has := func(rows []formRow, label string) bool {
		for _, r := range rows {
			if r.label == label {
				return true
			}
		}
		return false
	}
	if !has(right, "Average spend this try") || has(right, "Budget for 90% chance") {
		t.Fatal("suggested multiple copies")
	}
	vm.desk.replacement = "1"
	pressForm(t, left, "Update comparison")
	left, right = vm.deskRows()
	if !has(right, "Budget for 90% chance") {
		t.Fatal("repeat budget missing")
	}
	pressForm(t, left, "Recover from misses")
	vm.desk.budget = "2"
	vm.desk.base = "2"
	_, right = vm.deskRows()
	pressForm(t, right, "Search recovery routes")
	if vm.desk.problem == "" {
		t.Fatal("ignored purchase price")
	}
	vm.desk.base = "1"
	wait := jobQueue(vm)
	_, right = vm.deskRows()
	pressForm(t, right, "Search recovery routes")
	wait(t)
	if v := vm.desk.retries.result; v == nil || v.Budget != 1 {
		t.Fatal(v)
	}
}

func TestWorkspaceShortcuts(t *testing.T) {
	vm := deskFixture(t)
	if !vm.workspaceKey(0) || vm.desk.page != "Items" || !vm.pinned {
		t.Fatal("F4 did not pin the items page")
	}
	vm.changePage("Display")
	_, right := vm.deskRows()
	pressForm(t, right, "F5 · Watch")
	_, right = vm.deskRows()
	pressForm(t, right, "Progress")
	if !vm.workspaceKey(1) || vm.desk.page != "Progress" {
		t.Fatal(vm.desk.page)
	}
	other := deskFixture(t)
	other.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	if !other.workspaceKey(1) || other.desk.page != "Progress" {
		t.Fatal("shortcut lost on reopen")
	}
	other.desk.prefs.Pages[1] = "Off"
	if other.workspaceKey(1) || other.workspaceKey(3) || other.workspaceKey(-1) {
		t.Fatal("disabled shortcut still active")
	}
	other.desk.prefs.Pages[2] = "Plan"
	other.home = true
	if other.workspaceKey(2) {
		t.Fatal("item-specific page was available at home")
	}
}
