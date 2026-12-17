package ui

import (
	"testing"
	"time"

	"pricerth/internal/price"
	"pricerth/internal/watch"
)

func TestWatchFormsAndHome(t *testing.T) {
	vm := deskFixture(t)
	vm.res.Mine = &price.ItemSummary{Rarity: "Rare", BaseType: vm.item.BaseType}
	vm.res.Filters = []price.FilterRow{{ID: "test"}}
	vm.res.Compared = []price.Listing{{Divine: 2, Item: vm.res.Mine}}
	pressForm(t, vm.deskNav(), "Market")
	pressForm(t, vm.deskNav(), "Watch")
	left, _ := vm.deskRows()
	v := &vm.desk.watches
	v.ceiling = "2"
	pressForm(t, left, "Watch matching gear")
	l, e := vm.sessions.store.Watches()
	if e != nil || len(l.Rules) != 1 || !l.Rules[0].Unread {
		t.Fatal(l, e, vm.desk.problem)
	}
	_, right := vm.deskRows()
	pressForm(t, right, "Mark read")
	pressForm(t, left, "Materials")
	v.foundKind, v.foundLeague = v.kind, v.league
	v.picked = watch.Quote{ID: "test-orb", Name: "Test Orb", At: time.Now(), Unit: 0.1}
	v.quantity, v.target = "5", "0.5"
	left, _ = vm.deskRows()
	pressForm(t, left, "Watch this material")
	home := HomeCheck()
	home.Options.ProjectDir = vm.sessions.store.Dir
	h := home.model()
	h.redraw = func() {}
	pressForm(t, h.deskNav(), "Watch")
	_, right = h.deskRows()
	pressForm(t, right, "Pause")
	l, e = h.sessions.store.Watches()
	if e != nil || len(l.Rules) != 2 || l.Rules[0].Unread || !l.Rules[1].Paused || l.Rules[1].Alert.Price != .5 {
		t.Fatal(l, e)
	}
	pressForm(t, right, "Remove…")
	_, right = h.deskRows()
	pressForm(t, right, "Remove")
	l, e = h.sessions.store.Watches()
	if e != nil || len(l.Rules) != 1 || l.Rules[0].Offer == nil {
		t.Fatal("did not remove only exchange rule")
	}
}

func TestGearDiscountControlsAndFollowup(t *testing.T) {
	vm := deskFixture(t)
	vm.res.Mine = &price.ItemSummary{Rarity: "Rare", BaseType: vm.item.BaseType}
	vm.res.Filters = []price.FilterRow{{ID: "test"}}
	for _, name := range []string{"a", "b", "c", "d"} {
		vm.res.Compared = append(vm.res.Compared, price.Listing{Item: vm.res.Mine, Seller: name, Divine: 5})
	}
	vm.res.Compared[0].Divine = 2
	pressForm(t, vm.deskNav(), "Market")
	pressForm(t, vm.deskNav(), "Watch")
	l, _ := vm.deskRows()
	pressForm(t, l, "20%")
	vm.desk.watches.ceiling = "4"
	l, _ = vm.deskRows()
	pressForm(t, l, "Watch matching gear")
	_, r := vm.deskRows()
	pressForm(t, r, "20% · 1.6 div")
	list, e := vm.sessions.store.Watches()
	if e != nil || len(list.Rules) != 2 || !list.Rules[0].Unread || list.Rules[1].Unread || list.Rules[1].Target != 1.6 || list.Rules[1].BelowOthers != 20 {
		t.Fatal(list, e)
	}
}
