package ui

import (
	"context"

	"strings"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func simulationFixture(t *testing.T) *viewModel {
	t.Helper()
	vm := deskFixture(t)
	it, err := parser.Parse(`Item Class: Helmets
Rarity: Magic
Unassailable Ancestral Tiara of the Lightning
--------
Item Level: 82
--------
{ Prefix Modifier "Unassailable" (Tier: 1) }
96(92-100)% increased Energy Shield
{ Suffix Modifier "of the Lightning" (Tier: 2) }
+37(36-40)% to Lightning Resistance
`)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	p, err := craft.NewTargetPlanner(context.Background(), craft.Inputs{Engine: eng, Item: it, CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if err != nil {
		t.Fatal(err)
	}
	vm.item, vm.res.Item = it, it
	vm.target = targetState{backend: p, mods: p.Mods()}
	return vm
}
func jobQueue(vm *viewModel) func(*testing.T) {
	q := make(chan func(), 4)
	vm.post = func(f func()) { q <- f }
	return func(t *testing.T) {
		t.Helper()
		select {
		case f := <-q:
			f()
		case <-time.After(45 * time.Second):
			t.Fatal("did not finish", vm.desk.job)
		}
		if vm.desk.problem != "" {
			t.Fatal(vm.desk.problem)
		}
	}
}
func TestSandboxBranchesAndSessionSeparation(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Sandbox"
	wait := jobQueue(vm)
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	vm.savePlan()
	l, _ := vm.deskRows()
	pressForm(t, l, "Start simulation")

	wait(t)
	s := &vm.desk.sim
	var regal craft.CraftAction
	for _, a := range s.actions {
		if a.Name == "Regal Orb" {
			regal = a
			break
		}
	}
	if len(regal.Outcomes) == 0 {
		t.Fatal("no regal")
	}
	vm.simulate(regal, -1)
	wait(t)
	if s.current != 1 || s.frames[1].planner == nil || s.frames[1].state.Item.Rarity != parser.RarityRare || s.frames[1].paid != 1 {
		t.Fatal("did not advance")
	}
	_, r := vm.deskRows()
	wait(t)
	pressForm(t, r, "Undo")
	wait(t)
	if s.current != 0 {
		t.Fatal("undo")
	}
	vm.simulate(regal, 0)
	wait(t)
	if len(s.children(0)) != 2 || s.frames[2].paid != 1 || !strings.Contains(s.frames[2].note, "Chosen") {
		t.Fatal("branch")
	}
	if len(vm.sessions.current.History) > 0 || vm.item.Rarity != parser.RarityMagic {
		t.Fatal("affected real item")
	}
	wait(t)
	if len(s.actions) == 0 {
		t.Fatal("no followup steps")
	}
}

func TestBenchCustomBaseAndReturnToChecked(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.page = "Sandbox"
	wait := jobQueue(vm)
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	vm.enterBench()
	wait(t)
	s := &vm.desk.sim
	if len(s.locks) != 1 || len(s.actions) == 0 {
		t.Fatal("checked item was not prepared")
	}
	vm.pickBase()
	s.search = "Assassin Garb"
	s.level = "0"
	pressForm(t, vm.baseRows(), "Assassin Garb · Body Armours · Start")
	if vm.desk.problem == "" || s.custom {
		t.Fatal("accepted level zero")
	}
	s.level = "80"
	pressForm(t, vm.baseRows(), "Assassin Garb · Body Armours · Start")
	wait(t)
	wait(t)
	if !s.custom || s.frames[0].state.Item.BaseType != "Assassin Garb" || len(s.locks) > 0 || s.frames[0].state.Item.ItemLevel != 80 {
		t.Fatal("wrong base or leaked locks")
	}
	var chosen bool
	for _, row := range vm.stash() {
		for _, slot := range row.tiles {
			if slot.icon == "Orb of Transmutation" {
				slot.press()
				chosen = true
			}
		}
	}
	if !chosen {
		t.Fatal("missing currency")
	}
	_, r := vm.deskRows()
	r[0].tiles[0].press()
	wait(t)
	wait(t)
	if s.current != 1 || s.frames[1].state.Item.Rarity != parser.RarityMagic || s.frames[1].paid != 1 {
		t.Fatal("transmutation failed")
	}
	vm.startSimulation()
	wait(t)
	if s.custom || s.current != 0 || s.frames[0].paid != 0 || len(s.locks) != 1 || s.frames[0].state.Item != vm.item {
		t.Fatal("checked item was not restored")
	}
}
