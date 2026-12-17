package ui

import (
	"context"
	"os"
	"pricerth/internal/character"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"testing"
)

func TestAimPageAndCrafts(t *testing.T) {
	vm := simulationFixture(t)
	vm.toggleWorkspace()
	pressForm(t, vm.deskNav(), "Character")
	pressForm(t, vm.deskNav(), "Build goals")
	h := vm.characterView()
	h.profile.Goals["Life"] = 80
	h.profile.Goals["Lightning Resistance"] = 37
	vm.desk.aim.include = true
	vm.desk.aim.budget = "4"
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	wait := jobQueue(vm)
	l, _ := vm.deskRows()
	pressForm(t, l, "Find upgrades")
	wait(t)
	r := vm.desk.aim.result
	if r == nil || len(r.rolls) == 0 || r.actions < 2 || len(r.picks) == 0 {
		t.Fatal("missing craft comparisons", vm.desk.problem, r.actions, len(r.rolls))
	}
	_, rows := vm.deskRows()
	if !rowHas(rows, "Expected gap closed", "100.00%") {
		t.Fatal("missing results", rows)
	}
	pressForm(t, rows, "Inspect outcome in Sandbox")
	wait(t)
	if len(vm.desk.sim.frames) != 2 {
		t.Fatal("preview not recorded")
	}
	vm.desk.aim.budget = "3"
	_, rows = vm.aimRows()
	if !rowHas(rows, "Inputs changed. Find upgrades again.", "") {
		t.Fatal("stale comparison")
	}
}
func TestAimLocalBuild(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2")
	}
	vm := deskFixture(t)
	vm.desk.page = "Build goals"
	h := vm.characterView()
	h.imported = `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	raw, e := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if e != nil {
		t.Fatal(e)
	}
	it, e := parser.Parse(string(raw))
	if e != nil {
		t.Fatal(e)
	}
	vm.desk.library.manual = []candidate{{raw: string(raw), name: it.DisplayName(), item: it, cost: 5}}
	v := &vm.desk.aim
	v.build = true
	v.goals = character.BuildGoals{"Energy shield": {Value: 210}, "Movement multiplier": {Mode: character.Maintain}}
	run := jobQueue(vm)
	vm.runAim()
	run(t)
	if len(v.result.picks) != 1 || !v.result.picks[0].Complete {
		t.Fatal("could not meet target", v.result.note, v.result.checked, v.result.skipped)
	}
	t.Log(v.result.picks[0].Changes)
}
func TestAimPartialAndAlternate(t *testing.T) {
	item := &parser.Item{Class: "Boots", BaseType: "Boots"}
	r := &aimReport{build: true}
	r.source = &price.Result{Item: item}
	r.entries = []candidate{{item: item, raw: "fixture", cost: 2}}
	r.profile = character.Empty()
	goals := character.BuildGoals{"DPS": {Mode: character.Increase, Value: 20}}
	test := func(partial bool) {
		err := r.solve(t.Context(), goals, []string{"A", "B"}, buildLimits{}, func(_ context.Context, b string, _ []character.Replacement) (character.Performance, error) {
			after := 135.
			if b == "B" {
				after = 110
			}
			return character.Performance{Partial: partial, Shared: map[string]character.Change{"DPS": {Before: 100, After: after}}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	test(true)
	if len(r.picks) != 0 {
		t.Fatal("partial report")
	}
	test(false)
	if len(r.picks) != 1 || r.picks[0].Gain != .5 {
		t.Fatal(r.picks)
	}
}
