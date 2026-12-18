package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/price"
	"strings"
	"testing"
)

func TestBenchBudgetUnknownOmenAndUndo(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Sandbox"
	s := &vm.desk.sim
	s.add(simulationFrame{parent: -1})
	vm.desk.econ.Budget = 2
	f := simulationFrame{parent: 0}
	f.charge([]craft.Use{{Name: "Regal Orb", Known: true, Each: 1}, {Name: "Omen"}})
	s.add(f)
	if s.frames[1].paid != 1 || s.frames[1].unknown != 1 || !strings.Contains(vm.balanceRows()[0].label, "unknown") || !rowHas(s.consumption(vm.targetCost), "1 × Omen", "Unpriced") {
		t.Fatal("partial charge", vm.balanceRows(), s.consumption(vm.targetCost))
	}
	s.jump(0)
	f = simulationFrame{parent: 0}
	f.charge([]craft.Use{{Name: "Regal Orb", Known: true, Each: 1}})
	s.add(f)
	if !rowHas(vm.balanceRows(), "Practice budget left", vm.targetCost(1)) || len(s.consumption(vm.targetCost)) != 2 {
		t.Fatal("mixed branches", vm.balanceRows())
	}
	s.budgetInput = "0.5"
	vm.applyPracticeBudget()
	if !strings.Contains(vm.balanceRows()[0].label, "Over practice budget") || vm.desk.econ.Budget != 2 {
		t.Fatal("budget did not stay isolated")
	}
	s.budgetInput = "0"
	vm.applyPracticeBudget()
	if !rowHas(vm.balanceRows(), "Practice budget", "Unlimited") {
		t.Fatal("unlimited setting")
	}
}

func TestBenchRemovedAndChanged(t *testing.T) {
	start := simulationFrame{}
	start.state.Affixes = []htc.Placed{{Side: "prefix", Header: 1, Text: "Armour", Lines: []string{"20 Armour"}}, {Side: "suffix", Header: 2, Text: "Resistance", Lines: []string{"10% Resistance"}}}
	end := simulationFrame{}
	end.state.Affixes = []htc.Placed{{Side: "prefix", Header: 1, Text: "Armour", Lines: []string{"18 Armour"}}, {Side: "suffix", Header: 2, Text: "Dexterity"}}
	rows := end.removed(start)
	if len(rows) != 1 || !strings.Contains(rows[0].label, "Removed · 10% Resistance") || end.change(end.state.Affixes[0], start) != "Changed" || end.change(end.state.Affixes[1], start) != "New" {
		t.Fatal(rows)
	}
}

func TestBenchTiaraReplansThroughBothT1Prefixes(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Plan"
	vm.desk.econ.Budget = 3
	state := &vm.target
	state.keep = []string{"prefix|#% increased Energy Shield"}
	state.remove = []string{"suffix|+#% to Lightning Resistance"}
	state.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}, {ID: "prefix|#% increased Energy Shield\n+# to maximum Life", Tier: 1}}
	p := vm.plannerForItem()
	r, err := p.WithBudget(3).SolveGoals(t.Context(), state.goalsCopy())
	if err != nil || len(r.Routes) == 0 || r.Partial {
		t.Fatal("no initial route", err, r.Message)
	}
	state.result = r
	wait := jobQueue(vm)
	vm.tryPlanButton().buttons[0].action()
	wait(t)
	s := &vm.desk.sim
	for i, goal := range state.goals {
		a := s.selected
		if a == nil || s.recommended != a {
			for _, r := range s.frames[s.current].next.Routes {
				t.Log("route", r.Safe(), r.Supplies, r.Chance, r.Estimated, r.Loss, r.Known)
			}
			for _, a := range s.actions {
				t.Log(a.Step.Name, a.Step.OmenName, a.Evidence)
			}
			t.Fatalf("step %d missing recommendation: %s (%d routes, %d legal actions)", i+1, s.frames[s.current].next.Message, len(s.frames[s.current].next.Routes), len(s.actions))
		}
		t.Log(a.Name, a.Cost)
		if i == 0 && a.Step.Name != "Perfect Regal Orb" || i == 1 && a.Step.OmenName != "Omen of Dextral Erasure" {
			t.Fatal("wrong step", a.Name)
		}
		pick := -1
		for j, o := range a.Outcomes {
			if o.P > 0 && o.Added != nil && o.Added.Tier == 1 && "prefix|"+o.Added.Text == goal.ID {
				pick = j
				break
			}
		}
		if pick < 0 {
			t.Fatal("missing T1 outcome", goal.ID)
		}
		vm.simulate(*a, pick)
		wait(t)
		wait(t)
		if vm.desk.job != "" {
			wait(t)
		}
		frame := s.frames[s.current]
		if frame.depth != i+1 || frame.state.Affixes[0].Lines[0] != "96% increased Energy Shield" {
			t.Fatal("lost lock", frame.state.Affixes)
		}
	}
	f := s.frames[s.current]
	if !f.next.Complete || f.paid != 3 || f.unknown > 0 || s.selected != nil || len(f.state.Affixes) != 3 || len(s.consumption(vm.targetCost)) != 4 {
		t.Fatalf("not complete: paid %g, goals %t, %s", f.paid, f.next.Complete, f.next.Message)
	}
	if len(vm.item.Mods) != 2 || len(state.goals) != 2 || len(state.remove) != 1 {
		t.Fatal("simulation changed the price check or plan")
	}
}

func TestBenchTilePricesSeparateArmedOmen(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Sandbox"
	vm.Rates = price.Rates{ExaltedPerDivine: 200}
	vm.Unit = price.UnitExalted
	s := &vm.desk.sim
	s.group = "Orbs"
	s.omen = "Omen of Sinistral Exaltation"
	a := craft.CraftAction{Step: htc.Step{Currency: "exalt", Name: "Exalted Orb", Omen: "sinistral", OmenName: s.omen}, Known: true, Cost: 19.0 / 200, Uses: []craft.Use{{Name: "Exalted Orb", Known: true, Each: 1.0 / 200}, {Name: s.omen, Known: true, Each: 18.0 / 200}}}
	s.actions = []craft.CraftAction{a}
	r := vm.stash()
	tile := r[len(r)-1].tiles[0]
	if tile.caption != "1 ex" || !strings.Contains(tile.tip, "Total · 19 ex") || !strings.Contains(tile.tip, "18 ex") || vm.omenTile(s.omen).caption != "18 ex" {
		t.Fatal(tile.caption, tile.tip)
	}
	a.Uses[0] = craft.Use{Name: a.Step.Name}
	a.Known = false
	a.Cost = 18.0 / 200
	if vm.unitCaption(a, a.Step.Name) != "Unpriced" || vm.stepCaption(a) != "18 ex + unpriced" {
		t.Fatal("missing unit price presented as a quote")
	}
}

func TestBenchNarrowPreservesItemAndSpend(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open, vm.desk.page = true, "Sandbox"
	wait := jobQueue(vm)
	vm.startSimulation()
	wait(t)
	s := &vm.desk.sim
	_, right := vm.deskRows()
	narrow := vm.benchLayout(690, right)
	if narrow.side != 0 || len(narrow.header) != 2 || !narrow.header[0].tiles[0].small {
		t.Fatal("no fixed item")
	}
	narrow.header[1].buttons[1].action()
	if !s.itemOnly || vm.benchKey('1') || vm.benchLayout(690, right).side != 1 || vm.canDrop(&s.actions[0]) {
		t.Fatal("hidden currency target")
	}
	if !vm.benchKey(27) || s.itemOnly || !vm.benchKey('1') || !vm.benchKey(13) {
		t.Fatal("return to currency")
	}
	wait(t)
	wait(t)
	_, right = vm.deskRows()
	narrow = vm.benchLayout(690, right)
	if len(s.frames) != 2 || s.current != 1 {
		t.Fatal("roll lost")
	}
	wide := vm.benchLayout(1024, right)
	if len(wide.header) != 1 || wide.side != -1 || wide.header[0].tiles[0].small {
		t.Fatal("wide layout")
	}
	pressForm(t, narrow.header, "Undo")
	wait(t)
	if s.current != 0 {
		t.Fatal("undo")
	}
}
