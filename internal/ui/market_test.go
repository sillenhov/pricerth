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
