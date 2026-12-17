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

func TestCompareExportsInWorkspace(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Character"
	wait := jobQueue(vm)
	d := vm.characterView()
	xml := func(life string) string {
		return `<PathOfBuilding2><Build className="Witch" level="85"><PlayerStat stat="Life" value="` + life + `"/></Build><Items><Item id="1">Rarity: Rare
A
Base</Item><Slot name="Helmet" itemId="1"/></Items></PathOfBuilding2>`
	}
	d.input = xml("1200")
	vm.importBuild()
	wait(t)
	d.secondBuild = xml("1500")
	l, _ := vm.characterRows()
	pressForm(t, l, "Compare exports")
	wait(t)
	l, r := vm.characterRows()
	if d.result == nil || len(d.result.Changes) != 1 || r[2].value != "1200 → 1500  (+300 · +25.0%)" || d.profile.Build["Life"] != 1200 {
		t.Fatal(d.result, r[2].value)
	}
	pressForm(t, l, "Forget build data")
	if d.imported != "" || d.result != nil {
		t.Fatal("retained private import")
	}
}
