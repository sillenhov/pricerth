package ui

import (
	"pricerth/internal/price"
	"strings"
	"testing"
)

func TestMarketWorkspace(t *testing.T) {
	vm := deskFixture(t)
	vm.res.Basis = price.BasisBelow
	vm.res.Headline = price.Amount{Value: 2, Unit: price.UnitDivine}
	vm.res.OwnListing = &price.Listing{ID: "mine", Divine: 2}
	vm.res.Compared = []price.Listing{{ID: "mine", Divine: 2, Seller: "me"}, {ID: "other", Divine: 4, Seller: "other"}}
	vm.desk.page = "Evidence"
	left, right := vm.deskRows()
	if vm.desk.market.evidence.Independent != 1 || len(left) < 2 || len(right) < 2 {
		t.Fatal(left, right)
	}
	for _, row := range left {
		if strings.Contains(row.label, "Current estimate") {
			t.Fatal("bound shown as exact")
		}
	}
	vm.res = &price.Result{}
	vm.deskRows()
	if vm.desk.market.evidence.Independent != 0 {
		t.Fatal("stale market evidence")
	}
}

func TestRecordSaleAndReplayErrors(t *testing.T) {
	vm := deskFixture(t)
	vm.res.Mine = &price.ItemSummary{Rarity: "Rare", BaseType: "Steel Cap"}
	vm.res.Suggestions = &price.ListingPrices{Fair: 10, Quick: 9, Patient: 12}
	vm.res.Headline = price.Amount{Value: 10, Unit: price.UnitDivine}
	vm.res.Basis = price.BasisSimilar
	vm.desk.page = "Projects"
	vm.deskRows()
	for i := range 8 {
		vm.desk.projects.received = "12"
		if i >= 5 {
			vm.desk.projects.received = "10"
		}
		vm.recordSale()
		if vm.desk.problem != "" {
			t.Fatal(vm.desk.problem)
		}
	}
	lib, err := vm.sessions.store.LoadLibrary()
	if err != nil || len(lib.Sales) != 8 || lib.Sales[0].Quick != 9 || lib.Sales[0].Patient != 12 {
		t.Fatal(lib, err)
	}
	left, _ := vm.evidenceRows()
	if !rowHas(left, "Market error", "0.0%") {
		t.Fatal(left)
	}
	for _, x := range left {
		if x.label == "Personal asking price" {
			t.Fatal("adjustment should be paused")
		}
	}
}

func TestEvidenceFilterDraftAndSalePace(t *testing.T) {
	vm := deskFixture(t)
	vm.reprice = true
	vm.res.Filters = []price.FilterRow{{ID: "base"}, {ID: "Evasion Rating"}, {ID: "Energy Shield"}, {ID: "fire"}}
	vm.filters.init(vm.res)
	vm.filters.draft[3].Weight = 2
	vm.toggleWorkspace()
	vm.reviewRequirements(vm.res.Filters[1:3])
	if !vm.desk.open || vm.renderPage() != "Filters" || !vm.pinned || !vm.filters.draft[2].Required || !vm.filters.draft[0].Required || vm.filters.draft[3].Weight != 2 || vm.filters.pending || vm.filters.active() {
		t.Fatal("filter draft did not wait for Apply")
	}
	vm.desk.projects.hours = ".5"
	vm.desk.projects.received = "3"
	vm.recordSale()
	if len(vm.desk.projects.library.Sales) != 1 || saleTime(vm.desk.projects.library.Sales[0].Hours) != "30 min" {
		t.Fatal(vm.desk.problem)
	}
}
