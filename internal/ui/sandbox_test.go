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
	l, _ = vm.deskRows()
	pressForm(t, l, "Show available steps")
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
	pressForm(t, r, "Undo")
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
	vm.loadSimulationActions()
	wait(t)
	if len(s.actions) == 0 {
		t.Fatal("no followup steps")
	}
}
