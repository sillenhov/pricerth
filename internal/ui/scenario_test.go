package ui

import (
	"context"
	"os"
	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"strings"
	"testing"
)

func TestScenarioLocalBuilds(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2")
	}
	vm := simulationFixture(t)
	vm.desk.page = "Sandbox"
	run := jobQueue(vm)
	h := vm.characterView()
	h.imported = `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	h.secondBuild = strings.Replace(h.imported, "85", "84", 1)
	vm.alternateScenario()
	run(t)
	vm.startSimulation()
	vm.loadSimulationActions()
	run(t)
	for _, x := range vm.desk.sim.actions {
		if x.Name == "Regal Orb" {
			vm.simulate(x, 0)
			run(t)
			break
		}
	}
	if vm.desk.sim.current == 0 {
		t.Fatal("no regal")
	}
	_, rows := vm.sandboxRows()
	pressForm(t, rows, "Test this craft in PoB2")
	run(t)
	report := vm.desk.sim.frames[1].impact
	if report == nil || len(report.checks) != 2 {
		t.Fatal("missing comparison")
	}
	for _, check := range report.checks {
		if check.perf.Shared["Energy shield"].After < 214 || check.perf.Shared["Lightning resistance"].After-check.perf.Shared["Lightning resistance"].Before < 37 {
			t.Fatal(check)
		}
	}
}

func TestScenarioToRoadmap(t *testing.T) {
	vm := deskFixture(t)
	vm.desk.page = "Sandbox"
	vm.item.Properties = map[string]float64{"Energy Shield": 100}
	upgraded := *vm.item
	upgraded.Name = "Example"
	upgraded.Mods = []parser.Mod{{Type: parser.ModExplicit, Text: "+50 to maximum Energy Shield"}}
	f := simulationFrame{state: craft.CraftState{Item: &upgraded}, paid: 2, depth: 1}
	h := vm.characterView()
	h.profile.Goals["Energy Shield"] = 150
	h.profile.Goals["Life"] = 80
	c, e := vm.scenarioCandidate(f)
	if e != nil || c.item.Properties["Energy Shield"] != 150 || vm.item.Properties["Energy Shield"] != 100 {
		t.Fatal(c, e)
	}
	pressForm(t, vm.scenarioRows(f), "Compare with purchases")
	if len(vm.candidates()) != 0 || len(vm.upgradeCandidates()) != 1 {
		t.Fatal("mixed simulated and real offers")
	}
	ring := &parser.Item{Class: "Rings", Mods: []parser.Mod{{Text: "+80 to maximum Life"}}}
	r := scanReport{source: vm.res, profile: h.profile, entries: append(vm.upgradeCandidates(), candidate{item: ring, cost: 1, name: "Ring"})}
	if e := r.scan(context.Background(), func(*parser.Item) *price.ItemSummary { t.Fatal("valued hypothetical offer"); return nil }, 3, 0); e != nil || len(r.upgrades) == 0 || len(r.upgrades[0].Swaps) != 2 {
		t.Fatal(e, r.upgrades)
	}
	rows := vm.upgradeRows(&r, 0, 0, r.upgrades[0], h.profile.Totals(), false)
	pressForm(t, rows, "Save upgrade roadmap")
	l, _ := vm.roadRows()
	pressForm(t, l, "Confirm save")
	l, right := vm.roadRows()
	if !rowHas(l, "Still needed", vm.targetCost(3)) {
		t.Fatal(l, vm.desk.problem)
	}
	pressForm(t, right, "Mark complete")
	lib, err := vm.sessions.store.LoadLibrary()
	m, ok := lib.Road("A")
	if err != nil || !ok || !m.Steps[0].Done || m.Progress(h.profile).Remaining >= 3 {
		t.Fatal(m, err)
	}
}
