package ui

import (
	"pricerth/internal/craft"
	"slices"
	"strings"
	"testing"
)

func TestPlanPreviewKeepsExactRollsAndPreparesCopy(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Plan"
	s := &vm.target
	s.previewTab = "Target"
	s.keep = []string{"prefix|#% increased Energy Shield"}
	s.remove = []string{"suffix|+#% to Lightning Resistance"}
	s.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 2}}
	r := craft.TargetRoute{Known: true, Chance: .7, Steps: []string{"Regal Orb"}, Supplies: []craft.Supply{{Currency: "Regal Orb"}}}
	s.result = craft.TargetResult{Routes: []craft.TargetRoute{r}}
	rows := vm.previewRows()
	if rows[0].tiles[0].icon != "Ancestral Tiara" || !rowHas(rows, "96% increased Energy Shield", "T1 Keep") || !rowHas(rows, s.mod(s.goals[0].ID).TierText[2], "T2 or better") {
		t.Fatal("missing goal or locked roll", rows[1:])
	}
	wait := jobQueue(vm)
	pressForm(t, rows, "Try plan in Simulate")
	wait(t)
	sim := &vm.desk.sim
	if vm.renderPage() != "Sandbox" || sim.current != 0 || sim.selected == nil || sim.selected.Step.Name != "Regal Orb" || sim.recommended != sim.selected || !slices.Equal(sim.locks, s.keep) || sim.frames[0].paid != 0 {
		t.Fatal("route did not select a legal unspent step")
	}
	sim.selected = nil
	sim.recommended = nil
	r.Estimated = true
	sim.recommend(r)
	if sim.selected != nil {
		t.Fatal("promoted estimated step")
	}
	r.Estimated = false
	r.Loss = .01
	sim.recommend(r)
	if sim.selected != nil {
		t.Fatal("promoted risky step")
	}
}

func TestPlanPreviewDirectIntentAndSideSearch(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Plan"
	vm.target.previewTab = "Current"
	pressForm(t, vm.previewRows(), "Keep")
	if len(vm.target.keep) != 1 {
		t.Fatal("keep from preview")
	}
	pressForm(t, vm.previewRows(), "Clear keep")
	if len(vm.target.keep) != 0 {
		t.Fatal("clear intent")
	}
	pressForm(t, vm.previewRows(), "Remove")
	if len(vm.target.remove) != 1 {
		t.Fatal("remove from preview")
	}
	pressForm(t, vm.previewRows(), "Find a prefix · 3 open")
	if vm.target.previewTab != "" || vm.target.searchSide != "prefix" || len(vm.target.matches("suffix")) != 0 || len(vm.target.matches("prefix")) == 0 {
		t.Fatal("wrong search side")
	}
	vm.target.reset()
	if len(vm.target.matches("suffix")) == 0 {
		t.Fatal("reset did not release search filter")
	}
}

func TestPracticeGuidesTwoPrefixTiara(t *testing.T) {
	vm := simulationFixture(t)
	vm.desk.open = true
	vm.desk.page = "Plan"
	vm.practice = true
	wait := jobQueue(vm)
	pressForm(t, vm.planStartRows(), "Load Tiara example")
	s := &vm.target
	if s.previewTab != "Target" || len(s.keep) != 1 || len(s.remove) != 1 || len(s.goals) != 2 || s.goals[0].Tier != 1 || s.goals[1].Tier != 1 {
		t.Fatal("wrong example")
	}
	vm.goPanel("Sandbox")
	wait(t)
	bench := &vm.desk.sim
	for i := range bench.actions {
		if bench.actions[i].Step.Name == "Perfect Regal Orb" {
			bench.selected = &bench.actions[i]
			break
		}
	}
	if bench.selected == nil {
		t.Fatal("cannot simulate first step")
	}
	bench.inspect = true
	left, right := vm.sandboxRows()
	if right[0].tiles[0].press != nil {
		t.Fatal("card still rolls at random while picking a result")
	}
	found := 0
	for _, row := range left {
		for _, b := range row.buttons {
			if strings.HasPrefix(b.label, "Requested · T1") {
				found++
			}
		}
	}
	if found != 2 {
		t.Fatalf("expected two requested choices on page 1, got %d: %+v", found, left)
	}
}
