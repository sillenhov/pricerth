package ui

import (
	"testing"

	"pricerth/internal/price"
	"pricerth/internal/project"
)

func TestAttentionRestoreFiltersOnSavedItemOnly(t *testing.T) {
	vm := deskFixture(t)
	x, e := vm.sessions.store.SaveItem(project.WorkItem{Item: vm.item, League: "A", Page: "Plan"})
	if e != nil {
		t.Fatal(e)
	}
	o := &project.WatchOrigin{WorkID: x.ID, Filters: []price.FilterChoice{{ID: "life", Required: true, Weight: 2}, {ID: "guard", Required: true, Weight: 1}}}
	w := project.Watch{WatchRule: project.WatchRule{League: "A"}, Origin: o}
	var opened project.WorkItem
	vm.desk.items.open = func(y project.WorkItem) { opened = y }
	b, ok := vm.watchItemButton(w)
	if !ok {
		t.Fatal("no item action")
	}
	b.action()
	if opened.Page != "Filters" || opened.Review != o || opened.ID != x.ID {
		t.Fatal(opened)
	}
	vm.desk.items.review = opened.Review
	vm.desk.page = "Filters"
	vm.toggleWorkspace()
	if vm.renderPage() != "Valuation" || vm.desk.items.problem == "" {
		t.Fatal("silently dropped unrepeatable criteria")
	}
	vm.toggleWorkspace()
	s := &vm.filters
	s.init(&price.Result{League: "A", Filters: []price.FilterRow{{ID: "guard", LockOnly: true}, {ID: "life"}}})
	vm.restoreWatchFilters()
	if !s.dirty() || s.active() || s.weight(1) != "2×" || !s.required(0) || s.pending {
		t.Fatal(s)
	}
	for _, id := range []string{"missing", "life"} {
		s.reset()
		o.Filters[1].ID = id
		if id == "life" {
			s.original.League = "B"
		}
		vm.restoreWatchFilters()
		if s.problem == "" || s.dirty() {
			t.Fatal("applied incomplete or wrong-league criteria")
		}
	}
}
