package ui

import (
	"pricerth/internal/craft"
	"slices"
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
