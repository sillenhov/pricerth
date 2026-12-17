package ui

import (
	"strings"
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

func waitingForPrice() *viewModel {
	vm := newViewModel(rareRing(), "")
	vm.redraw = func() {}
	vm.targets, vm.crafts = true, true
	vm.Rates = testRates
	vm.applyUpdate(price.Update{Source: price.SourceResult{Source: price.SourceTrade, Pending: true, Estimate: ex(.77), Listings: 6, Confidence: price.ConfidenceMedium}})
	return vm
}
func TestPendingWorkspace(t *testing.T) {
	vm := waitingForPrice()
	vm.toggleWorkspace()
	if a := vm.answer(); !strings.Contains(a.Hint, "Workspace") || !strings.Contains(a.Hint, "Provisional") || vm.desk.open || !vm.holdTimer() {
		t.Fatalf("queued %+v", a)
	}
	vm.toggleWorkspace()
	if vm.holdTimer() || vm.desk.pendingOpen {
		t.Fatal("second F3 did not cancel")
	}
	vm.toggleWorkspace()
	vm.applyFinal(similarResult())
	if !vm.desk.open || vm.desk.page != "Plan" || vm.desk.pendingOpen || !vm.pinned {
		t.Fatal("missing queued workspace")
	}
	vm.toggleWorkspace()
	if vm.desk.open || vm.pinned {
		t.Fatal("pin leaked")
	}
}
func TestPendingFind(t *testing.T) {
	for _, tc := range []struct{ q, want string }{
		{"build\r", "Build goals"}, {"trenz\b\r", "Trends"}, {"price\r", "Find"}, {"build", "Find"}, {"build\rX", "Find"}, {"detach\r", "Find"}, {"\x1b", ""},
	} {
		t.Run(tc.q, func(t *testing.T) {
			vm := waitingForPrice()
			vm.desk.items.open = func(project.WorkItem) { t.Fatal("unexpected action") }
			vm.toggleCommands()
			for _, k := range tc.q {
				if !vm.commandKey(k) {
					t.Fatalf("key %q", k)
				}
			}
			if vm.desk.open || vm.target.query != "" {
				t.Fatal("opened before result")
			}
			if tc.want != "" && !strings.Contains(vm.answer().Hint, vm.desk.find.query) {
				t.Fatal(vm.answer().Hint)
			}
			vm.applyFinal(similarResult())
			if vm.renderPage() != tc.want || vm.desk.open != (tc.want != "") || vm.desk.pendingOpen {
				t.Fatalf("got %q, want %q", vm.renderPage(), tc.want)
			}
		})
	}
	vm := waitingForPrice()
	vm.toggleCommands()
	vm.applyFinal(nil)
	vm.toggleWorkspace()
	vm.toggleCommands()
	if vm.desk.open || vm.holdTimer() || vm.desk.find.active {
		t.Fatal("failed check left a queued action")
	}
}
