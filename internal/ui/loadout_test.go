package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"pricerth/internal/character"
	"pricerth/internal/parser"
)

func TestBuildLimitsRequireKnownTotals(t *testing.T) {
	vm := deskFixture(t)
	h := vm.characterView()
	p := character.Performance{Shared: map[string]character.Change{"Cold resistance": {Label: "Cold resistance", Before: 75, After: 74}}}
	results := []shopResult{{perf: p}}
	pressForm(t, vm.limitRows(results), "Protect build stats")
	pressForm(t, vm.limitRows(results), "Cold resistance")
	pressForm(t, vm.limitRows(results), "Set minimum")
	if len(h.limits.problems(p)) != 1 || len(h.limits.problems(character.Performance{})) != 1 {
		t.Fatal("unverified floor")
	}
	pressForm(t, vm.limitRows(results), "Cold resistance")
	h.limits.value = "74"
	pressForm(t, vm.limitRows(results), "Set minimum")
	if len(h.limits.problems(p)) != 0 {
		t.Fatal("exact threshold")
	}
	pressForm(t, vm.limitRows(results), "Cold resistance")
	pressForm(t, vm.limitRows(results), "Remove limit")
	if len(h.limits.minimum) != 0 {
		t.Fatal("still protected")
	}
}

func TestGearLocksKeepSelectedRing(t *testing.T) {
	vm := deskFixture(t)
	p := vm.characterView()
	p.profile.Items["Ring 1"] = character.Gear{Name: "Equipped"}
	p.profile.Goals["Life"] = 80
	vm.desk.deals.gear = true
	_, right := vm.opportunityRows()
	pressForm(t, right, "Ring 1")
	r := scanReport{held: p.held, profile: p.profile, source: vm.res, entries: []candidate{{name: "Ring", item: &parser.Item{Class: "Rings", Mods: []parser.Mod{{Text: "+80 to maximum Life"}}}, cost: 1}}}
	if err := r.scan(context.Background(), nil, 1, 0); err != nil || len(r.upgrades) != 1 || r.upgrades[0].Swaps[0].Slot != "Ring 2" {
		t.Fatal(err, r.upgrades)
	}
	vm.desk.deals.report = &r
	_, right = vm.opportunityRows()
	pressForm(t, right, "Keep Ring 1")
	if vm.desk.deals.report != nil {
		t.Fatal("stale report survived changing slot lock")
	}
}

func TestFromPinnedEquipment(t *testing.T) {
	vm, other := deskFixture(t), deskFixture(t)
	raw, e := os.ReadFile("../craft/testdata/items/ring_normal_sapphire.txt")
	if e != nil {
		t.Fatal(e)
	}
	other.item, e = parser.Parse(string(raw))
	if e != nil {
		t.Fatal(e)
	}
	other.sessions.store.Dir = vm.sessions.store.Dir
	var g projectWindows
	g.join(vm, func() {})
	g.join(other, func() {})
	vm.desk.page = "Opportunities"
	if len(vm.openEquipment()) != 0 {
		t.Fatal("imported a quick check")
	}
	other.pinned = true
	other.res.League = "Other"
	if len(vm.openEquipment()) != 0 {
		t.Fatal("other league")
	}
	other.res.League = "A"
	choices := vm.openEquipment()
	if len(choices) != 1 || choices[0].item.Note != nil || strings.Contains(choices[0].raw, "~b/o") {
		t.Fatal("unfiltered import")
	}
	vm.desk.library.ask = "1.25"
	pressForm(t, vm.candidateRows(), "Add "+choices[0].name)
	if len(vm.openEquipment()) != 0 || len(vm.desk.library.manual) != 1 || vm.desk.library.manual[0].cost != 1.25 {
		t.Fatal("duplicate or mispriced candidate")
	}
	other.leave()
	if len(vm.candidates()) != 1 {
		t.Fatal("closing the source discarded the candidate")
	}
}

func TestPairedUpgradeLocalEngine(t *testing.T) {
	if os.Getenv("PRICERTH_POB_TEST") != "1" {
		t.Skip("requires local PoB2 checkout")
	}
	vm := deskFixture(t)
	h := vm.characterView()
	h.imported = `<PathOfBuilding2><Build className="Witch" level="85" characterLevelAutoMode="false"><PlayerStat stat="Life" value="65"/></Build><Items/></PathOfBuilding2>`
	h.profile.Goals = character.Values{"Lightning Resistance": 37, "Cold Resistance": 26}
	vm.desk.deals.gear = true
	vm.desk.deals.budget, vm.desk.deals.minimum = "3", "0"
	for _, file := range []string{"magic_tiara", "ring_normal_sapphire"} {
		vm.desk.library.input = "../craft/testdata/items/" + file + ".txt"
		vm.desk.library.ask = "1"
		vm.addCandidate()
	}
	wait := jobQueue(vm)
	vm.scanOffers()
	wait(t)
	r := vm.desk.deals.report
	if len(r.upgrades) == 0 || len(r.upgrades[0].Swaps) != 2 {
		t.Fatal("missing pair", r.upgrades)
	}
	_, right := vm.opportunityRows()
	pressForm(t, right, "Test this setup in PoB2")
	wait(t)
	if p := r.verified[0]; p.Shared["Energy shield"].After != 214 || p.Shared["Cold resistance"].After-p.Shared["Cold resistance"].Before != 26 {
		t.Fatal(p)
	}
	_, right = vm.opportunityRows()
	pressForm(t, right, "Test next 1 in PoB2")
	wait(t)
	if len(r.verified) != 2 {
		t.Fatal("did not verify remaining alternative", r.failed)
	}
	_, right = vm.opportunityRows()
	pressForm(t, right, "Protect build stats")
	_, right = vm.opportunityRows()
	pressForm(t, right, "Energy shield")
	h.limits.value = "215"
	_, right = vm.opportunityRows()
	pressForm(t, right, "Set minimum")
	_, right = vm.opportunityRows()
	if !strings.Contains(fmt.Sprint(right), "Outside your build limits") {
		t.Fatal("paired setup passed an unmet limit")
	}
	pressForm(t, right, "Passing checks only")
	_, right = vm.opportunityRows()
	if !strings.Contains(fmt.Sprint(right), "No tested setup") {
		t.Fatal("failed limit still visible")
	}
	left, _ := vm.characterRows()
	pressForm(t, left, "Forget build data")
	if vm.desk.deals.report != nil {
		t.Fatal("retained build after forget")
	}
}

func TestGearProgressionViews(t *testing.T) {
	vm := deskFixture(t)
	h := vm.characterView()
	h.profile.Goals["Life"] = 100
	vm.desk.deals.gear = true
	vm.desk.deals.budget = "4"
	vm.desk.deals.minimum = "0"
	life := func(class string, n int) *parser.Item {
		return &parser.Item{Class: class, Mods: []parser.Mod{{Text: fmt.Sprintf("+%d to maximum Life", n)}}}
	}
	r := &scanReport{source: vm.res, profile: h.profile, entries: []candidate{{name: "Ring", item: life("Rings", 20), cost: .2}, {name: "Helmet", item: life("Helmets", 80), cost: 3}}}
	if err := r.scan(context.Background(), nil, 4, 0); err != nil {
		t.Fatal(err)
	}
	vm.desk.deals.report = r
	if len(r.upgrades[0].Swaps) != 2 || len(r.bySlot) != 3 {
		t.Fatal(r.upgrades, r.bySlot)
	}
	right, idx := vm.rankUpgrades(nil, r, false)
	pressForm(t, right, "Gain per divine")
	right, idx = vm.rankUpgrades(nil, r, false)
	if r.setups[idx[0]].Cost != .2 || r.upgrades[0].Cost != 3.2 {
		t.Fatal("unstable sorting", idx)
	}
	pressForm(t, right, "Best per slot")
	_, idx = vm.rankUpgrades(nil, r, false)
	if len(idx) != 3 {
		t.Fatal(idx)
	}
	n := idx[0]
	r.entries[0].item.Requirements.Dex = 70
	r.verified = map[int]character.Performance{n: {Shared: map[string]character.Change{"Dexterity": {After: 69}}}}
	if len(r.issues(n, &h.limits)) == 0 {
		t.Fatal("unmet attribute passed")
	}
	r.verified[n].Shared["Dexterity"] = character.Change{After: 70}
	vm.desk.deals.passingOnly = true
	_, idx = vm.rankUpgrades(nil, r, true)
	if len(idx) != 1 || idx[0] != n {
		t.Fatal("untested or misidentified verification", idx)
	}
	vm.desk.sim.frames = make([]simulationFrame, 2)
	vm.desk.sim.current = 1
	vm.desk.sim.frames[1].state.Item = life("Helmets", 95)
	vm.desk.sim.frames[1].paid = 8
	_, right = vm.opportunityRows()
	for _, text := range []string{"Budget left", "Sandbox result", "over budget", "95 / 100"} {
		if !strings.Contains(fmt.Sprint(right), text) {
			t.Fatal(text, right)
		}
	}
}
