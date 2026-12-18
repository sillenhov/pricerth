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
	// The race detector can exceed the production interpreter deadline on a full rare pool.
	eng.SetBudget(5 * time.Minute)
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
	vm.desk.open = true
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
	if b := vm.band(); b.Title != "Assassin Garb" || !strings.Contains(b.text(), "level 80") || !strings.Contains(b.text(), "Custom base") {
		t.Fatalf("wrong simulated header: %+v", b)
	}
	vm.desk.page = "Valuation"
	if vm.band().Title != vm.item.DisplayName() {
		t.Fatal("simulation replaced the price header")
	}
	vm.desk.page = "Sandbox"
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

func TestBenchManualNumbersAndFinishes(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Sandbox"
	wait := jobQueue(vm)
	vm.enterBench()
	wait(t)
	s := &vm.desk.sim
	vm.openModEditor("prefix", 1)
	e := s.edit
	if e.family == "" || len(e.values) != 1 || e.values[0] != "96" {
		t.Fatalf("missing current roll %q %v", e.family, e.values)
	}
	p := s.frames[0].planner
	locked := []string{e.family}
	if _, err := p.Edit(t.Context(), 1, nil, nil, locked); err == nil {
		t.Fatal("removed locked mod")
	}
	if _, err := p.Edit(t.Context(), 1, &e.options[e.index], []float64{101}, nil); err == nil {
		t.Fatal("accepted out-of-tier value")
	}
	e.values[0] = "99"
	vm.saveEdit(false)
	wait(t)
	wait(t)
	if s.current != 1 || s.frames[1].paid != 0 || !strings.Contains(s.frames[1].state.Affixes[1].Lines[0], "99%") && !strings.Contains(s.frames[1].state.Affixes[0].Lines[0], "99%") {
		t.Fatal("edit failed", s.frames[1].state.Affixes)
	}
	vm.openModEditor("suffix", 2)
	vm.saveEdit(true)
	wait(t)
	wait(t)
	if len(s.frames[2].state.Affixes) != 1 || len(vm.item.Mods) != 2 {
		t.Fatal("remove failed")
	}
	vm.openModEditor("prefix", 0)
	e = s.edit
	found := false
	for i, opt := range e.options {
		if opt.ID == locked[0] {
			t.Fatal("duplicate family")
		}
		if opt.ID == "prefix|+# to maximum Energy Shield" && opt.Tier == 1 {
			e.choose(i)
			found = true
		}
	}
	if !found {
		t.Fatal("missing eligible T1 energy shield")
	}
	vm.saveEdit(false)
	wait(t)
	wait(t)
	f := s.frames[s.current]
	if f.state.Item.Rarity != parser.RarityRare || f.paid > 0 || f.unknown > 0 || len(f.state.Affixes) != 2 {
		t.Fatal("new prefix failed")
	}
	if _, err := p.PreviewFinish(t.Context(), f.state, locked, "Vaal Orb", false, 0); err == nil {
		t.Fatal("finish ignored locks")
	}
	vm.previewFinish("Omen of Sanctification", false)
	wait(t)
	if !s.frames[s.current].state.Item.Sanctified || s.frames[s.current].paid != 2 {
		t.Fatal("sanctification")
	}
	s.jump(3)
	vm.previewFinish("Vaal Orb", false)
	wait(t)
	if !s.frames[s.current].state.Item.Corrupted || f.state.Item.Corrupted {
		t.Fatal("corruption")
	}
	vm.previewFinish("Architect's Orb", true)
	wait(t)
	if !s.frames[s.current].destroyed || s.frames[s.current].paid != 2 {
		t.Fatal("architect")
	}
	l, _ := vm.deskRows()
	pressForm(t, l, "Undo")
	if !s.frames[s.current].state.Item.Corrupted || s.frames[s.current].paid != 1 {
		t.Fatal("undo")
	}
	vm.previewFinish("Architect's Orb", false)
	wait(t)
	if !s.frames[s.current].state.Item.TwiceCorrupted || vm.item.Corrupted {
		t.Fatal("survival")
	}
}

func TestBenchKeyboardAndStaleDrop(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Sandbox"
	wait := jobQueue(vm)
	vm.enterBench()
	wait(t)
	s := &vm.desk.sim
	if !vm.benchKey('1') || s.selected == nil || !vm.benchKey(27) || s.selected != nil {
		t.Fatal("select/cancel")
	}
	var drop func()
	for _, r := range vm.stash() {
		for _, tile := range r.tiles {
			if tile.icon == "Regal Orb" {
				drop = tile.drop
			}
		}
	}
	if drop == nil {
		t.Fatal("missing drag target")
	}
	drop()
	wait(t)
	wait(t)
	drop()
	if vm.desk.job != "" || s.current != 1 || s.frames[1].paid != 1 || s.selected != nil {
		t.Fatal("stale drop repeated")
	}
}

func TestBenchRerollAndLocks(t *testing.T) {
	vm := simulationFixture(t)
	p := vm.plannerForItem()
	base := p.State()
	actions, err := p.SimulationActions(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range actions {
		if a.Step.Currency != "divine" {
			continue
		}
		changed := false
		for seed := range uint64(4) {
			rolled, err := p.Simulate(t.Context(), base, nil, a, -1, seed)
			if err != nil || len(rolled.Affixes) != 2 {
				t.Fatal(err)
			}
			for i, m := range rolled.Affixes {
				if m.Tier != base.Affixes[i].Tier || m.ModID != base.Affixes[i].ModID {
					t.Fatal("reroll changed tier")
				}
				if m.Lines[0] != base.Affixes[i].Lines[0] {
					changed = true
				}
			}
		}
		if !changed {
			t.Fatal("all rerolls identical")
		}
		if _, err := p.Simulate(t.Context(), base, []string{"prefix|#% increased Energy Shield"}, a, -1, 1); err == nil {
			t.Fatal("reroll changed a lock")
		}
		return
	}
	t.Fatal("missing Divine Orb")
}

func TestBenchFreshBaseAtHome(t *testing.T) {
	vm := deskFixture(t)
	vm.home = true
	vm.desk.open = true
	vm.item, vm.res = nil, nil
	vm.targets = false
	vm.target = targetState{}
	wait := jobQueue(vm)
	vm.goPanel("Sandbox")
	s := &vm.desk.sim
	if !s.picker {
		t.Fatal("missing base chooser without a check")
	}
	s.query = "ancestral tiara"
	vm.submitBenchSearch()
	pressForm(t, vm.baseRows(), "Ancestral Tiara · Helmets · Start")
	wait(t)
	wait(t)
	if !s.custom || s.frames[0].state.Item.Rarity != parser.RarityNormal {
		t.Fatal("wrong base")
	}
	if b := vm.band(); b.Title != "Ancestral Tiara" || !strings.Contains(b.text(), "Custom base") {
		t.Fatalf("home header: %+v", b)
	}
	_, right := vm.deskRows()
	pressForm(t, right, "Add prefix · free")
	if s.edit == nil || s.edit.side != "prefix" {
		t.Fatal("empty prefix shortcut did not start an edit")
	}
	for i, m := range s.edit.options {
		if m.ID == "prefix|#% increased Energy Shield" && m.Tier == 1 {
			s.edit.choose(i)
			s.edit.values[0] = "98"
			vm.saveEdit(false)
			wait(t)
			wait(t)
			f := s.frames[s.current]
			if f.state.Item.Rarity != parser.RarityMagic || f.paid > 0 || f.unknown > 0 || len(f.state.Affixes) != 1 || f.state.Affixes[0].Lines[0] != "98% increased Energy Shield" {
				t.Fatal("bad manual start", f.state.Affixes)
			}
			for _, a := range s.actions {
				if a.Step.Name == "Regal Orb" && a.Step.Omen == "" {
					vm.simulate(a, -1)
					wait(t)
					wait(t)
					end := s.frames[s.current]
					if end.state.Item.BaseType != "Ancestral Tiara" || end.state.Item.Rarity != parser.RarityRare || end.unknown != 1 || end.price != 0 {
						t.Fatal("mixed checked and custom data")
					}
					return
				}
			}
			t.Fatal("no regal step")
		}
	}
	t.Fatal("fresh base had no eligible prefix")
}
