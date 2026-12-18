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
	pressForm(t, vm.deskNav(), "Saved")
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
