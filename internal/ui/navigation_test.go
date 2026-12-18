package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"pricerth/internal/price"
)

func TestJourneyPageMemory(t *testing.T) {
	vm := deskFixture(t)
	vm.reprice = true
	vm.res.Filters = []price.FilterRow{{ID: "base"}}
	vm.filters.init(vm.res)
	vm.Panel = panelDetails
	vm.toggleWorkspace()
	press := func(s string) { t.Helper(); pressForm(t, vm.deskNav(), s) }
	press("Price")
	press("Filters")
	vm.filters.toggle(0)
	press("Craft")
	if vm.renderPage() != "Plan" {
		t.Fatal(vm.renderPage())
	}
	press("Back")
	if vm.renderPage() != "Filters" || !vm.filters.required(0) {
		t.Fatal("lost draft")
	}
	for _, tool := range []string{"Activity", "Layout"} {
		vm.toggleCommands()
		pressFormPrefix(t, vm.commands(), tool)
		if vm.renderPage() != tool {
			t.Fatal(vm.renderPage())
		}
		vm.commandKey(27)
		if vm.renderPage() != "Filters" {
			t.Fatal("lost place")
		}
	}
	press("Saved")
	press("Price")
	if vm.renderPage() != "Filters" {
		t.Fatal("section memory")
	}
	vm.toggleWorkspace()
	if vm.pinned || vm.Panel != panelDetails {
		t.Fatal("popup changed")
	}
}
func TestJourneyScopedCalculation(t *testing.T) {
	for _, stale := range []bool{false, true} {
		vm := deskFixture(t)
		vm.toggleWorkspace()
		vm.goPanel("Compare")
		q := make(chan func(), 1)
		vm.post = func(f func()) { q <- f }
		applied := false
		vm.startJob("Comparing", true, func(context.Context) (func(), error) { return func() { applied = true }, nil })
		vm.goPanel("Valuation")
		if stale {
			vm.res = &price.Result{Item: vm.item}
		}
		select {
		case done := <-q:
			done()
		case <-time.After(3 * time.Second):
			t.Fatal("no reply")
		}
		if applied == stale || vm.renderPage() != "Valuation" || vm.desk.job != "" {
			t.Fatal("late calculation")
		}
	}
}
func pressFormPrefix(t *testing.T, bs []formButton, name string) {
	t.Helper()
	for _, b := range bs {
		if strings.HasPrefix(b.label, name) {
			b.action()
			return
		}
	}
	t.Fatal(name)
}
