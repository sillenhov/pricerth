package ui

import (
	"pricerth/internal/price"
	"pricerth/internal/project"
	"testing"
	"time"
)

func TestSectionsFindAndLayout(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleWorkspace()
	for _, page := range []string{"Price", "Craft", "Saved", "Settings"} {
		pressForm(t, vm.deskNav(), page)
		vm.deskRows()
	}
	vm.changePage("Plan")
	vm.desk.job = "test"
	vm.toggleCommands()
	if vm.renderPage() != "Find" || vm.desk.job != "test" {
		t.Fatal("interrupted plan")
	}
	for _, k := range "price tren" {
		vm.commandKey(k)
	}
	vm.commandKey(13)
	if vm.desk.page != "Trends" || vm.desk.find.active || vm.desk.job != "" {
		t.Fatal(vm.desk.page)
	}
	var copy project.WorkItem
	vm.desk.items.open = func(w project.WorkItem) { copy = w }
	vm.toggleCommands()
	for _, k := range []string{"Top right", "Wider", "Detach copy"} {
		_, right := vm.deskRows()
		pressForm(t, right, k)
	}
	if copy.Page != "Trends" || copy.Item != vm.item {
		t.Fatal(copy)
	}
	x, y := dockPosition(rect{-1080, 0, 1080, 800}, 2, 840, 600)
	if x != -852 || y != 12 {
		t.Fatal(x, y)
	}
	other := deskFixture(t)
	other.setupWorkspace(Options{ProjectDir: vm.sessions.store.Dir})
	other.desk.open = true
	other.changePage("Trends")
	if other.windowDock() != 2 || other.panelSize().Width != 1200 {
		t.Fatal(other.panelSize())
	}
	other.changePage("Plan")
	if other.windowDock() != 0 {
		t.Fatal(other.panelSize())
	}
}
func TestSectionsCancelAndBack(t *testing.T) {
	vm := deskFixture(t)
	vm.toggleCommands()
	vm.commandKey(27)
	if vm.desk.open || vm.desk.find.active {
		t.Fatal("did not return to popup")
	}
	vm.toggleWorkspace()
	vm.toggleCommands()
	cancelled := false
	vm.stopPlan = func() { cancelled = true }
	vm.target.solving = true
	_, right := vm.deskRows()
	pressForm(t, right, "Cancel planner search")
	if !cancelled || vm.target.solving {
		t.Fatal("not stopped")
	}
	vm.commandKey(27)
	if vm.renderPage() != "Plan" || !vm.desk.open {
		t.Fatal("lost workspace")
	}
}

func TestRecentPricesUseCheckedItemAndOpenHistory(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.open, vm.desk.page = true, "Valuation"
	tr := &vm.desk.trend
	tr.current = vm.res
	tr.loaded = true
	now := time.Now()
	for i, div := range []float64{2, 4, 3, 1, 6} {
		tr.data.Estimates = append(tr.data.Estimates, price.TrendPoint{At: now.Add(-time.Hour * time.Duration(i)), Divine: div})
	}
	rows := vm.recentPrices()
	if len(rows) != 6 || rows[2].fraction != .5 || rows[3].fraction != 1 || rows[2].value != vm.estimateText(2) {
		t.Fatal(rows)
	}
	vm.desk.noHistory = true
	if len(vm.recentPrices()) != 0 {
		t.Fatal("disabled history still visible")
	}
	vm.desk.noHistory = false
	rows[2].buttons[0].action()
	if vm.desk.page != "Trends" || tr.tab != "Estimate" || tr.loaded {
		t.Fatal("did not open trend data")
	}
}

func TestCraftMoreGroupsAdvancedPlanning(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.open, vm.desk.page = true, "Plan"
	rows := vm.deskNav()
	if len(rows) < 2 || len(rows[1].buttons) != 3 {
		t.Fatal(rows)
	}
	pressForm(t, rows, "More")
	pressForm(t, vm.deskNav(), "Recreate")
	if vm.desk.page != "Recreate" {
		t.Fatal("missing advanced planner")
	}
}
