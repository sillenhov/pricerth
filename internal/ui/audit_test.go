package ui

import (
	"pricerth/internal/price"
	"pricerth/internal/watch"
	"testing"
	"time"
)

func TestPricingAudit(t *testing.T) {
	vm := deskFixture(t)
	vm.res.Mine = &price.ItemSummary{Sockets: 1}
	_, r := vm.evidenceRows()
	pressForm(t, r, "Rune replacement costs")
	vm.desk.market.audit.options = []watch.Quote{{Name: "Fire", Unit: 2, At: time.Now()}}
	l, _ := vm.evidenceRows()
	for range 2 {
		pressForm(t, l, "Fire · "+vm.targetCost(2))
	}
	_, r = vm.evidenceRows()
	if !rowHas(r, "Replacement cost", vm.targetCost(2)) || len(vm.desk.market.audit.basket) != 1 {
		t.Fatal("socket limit")
	}
	pressForm(t, l, "Back to evidence")
	_, r = vm.evidenceRows()
	pressForm(t, r, "Pricing diagnostics")
	l, _ = vm.evidenceRows()
	pressForm(t, l, "Price")
	if vm.desk.market.audit.page != "Price" {
		t.Fatal("page switch")
	}
}
