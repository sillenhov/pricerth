package ui

import (
	"slices"
	"testing"
	"time"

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

func TestOwnershipHistoryNoInventedProfit(t *testing.T) {
	vm := deskFixture(t)
	now := time.Now()
	h := project.Holding{Item: vm.item, Name: "Test", Quantity: 1, League: "A", Listing: &project.ListingLog{Changes: []project.AskChange{{At: now.Add(-40 * time.Hour), Unit: 5}, {At: now, Unit: 4}}}}
	var opened project.WorkItem
	vm.desk.items.open = func(y project.WorkItem) { opened = y }
	rows := vm.holdingTimeline(h, now)
	has := func(label string) bool {
		return slices.ContainsFunc(rows, func(r formRow) bool { return r.label == label })
	}
	if !has("Estimated net unknown · missing cost") || has("Estimated net at ask per unit") {
		t.Fatal(rows)
	}
	pressForm(t, rows, "Recheck saved item")
	if opened.Asks != [2]float64{5, 4} || opened.Page != "Valuation" {
		t.Fatal(opened)
	}
	h.PaidKnown = true
	h.Paid = 2
	rows = vm.holdingTimeline(h, now)
	if !has("Estimated net at ask per unit") {
		t.Fatal(rows)
	}
}
