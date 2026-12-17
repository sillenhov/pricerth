package ui

import (
	"pricerth/internal/parser"
	"testing"
)

func TestCharacterProfile(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Character"
	vm.item.Mods = []parser.Mod{{Text: "+26% to Fire Resistance"}}
	vm.equip(vm.item)
	_, r := vm.deskRows()
	pressForm(t, r, "Fire res")
	d := vm.characterView()
	d.minimum = "75"
	vm.characterGoals()
	l, _ := vm.deskRows()
	pressForm(t, l, "Save profile")
	d.profile.Goals["Fire Resistance"] = 30
	pressForm(t, l, "Reload saved")
	if vm.characterView().profile.Goals["Fire Resistance"] != 75 || vm.characterView().profile.Totals()["Fire Resistance"] != 26 {
		t.Fatal(vm.desk.problem)
	}
	if p, err := vm.sessions.store.LoadProfile("different league"); err != nil || len(p.Items) != 0 {
		t.Fatal("unexpected league profile")
	}
}
