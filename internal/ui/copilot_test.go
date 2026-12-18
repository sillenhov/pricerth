package ui

import (
	"context"
	"strings"
	"testing"

	"pricerth/internal/craft"
	"pricerth/internal/project"
)

func TestCopilotReplansWithoutPostingSpend(t *testing.T) {
	vm := simulationFixture(t)
	vm.sessions.budget = "8"
	vm.target.keep = []string{"prefix|#% increased Energy Shield"}
	vm.target.remove = []string{"suffix|+#% to Lightning Resistance"}
	vm.target.goals = []craft.Goal{{ID: "prefix|+# to maximum Energy Shield", Tier: 1}}
	vm.savePlan()
	run := func() {
		id, goals := vm.target.begin()
		b := vm.sessionPlanner()
		res, err := solveTargets(context.Background(), b, goals, vm.target.keep, vm.target.remove)
		if !vm.finishPlan(id, b, res, err) || err != nil || !vm.guideActive() || vm.sessions.guide.name == "" {
			t.Fatalf("missing guide %T %+v %v", b, vm.sessions.guide, err)
		}
	}
	run()
	logs, err := vm.sessions.store.List()
	if err != nil || len(logs) != 1 || !logs[0].NextKnown || logs[0].Next == "" || len(logs[0].History) != 0 {
		t.Fatal(err, logs)
	}
	vm.sessions.editing = true
	vm.confirmStep()
	if len(vm.sessions.current.History) != 0 || vm.sessions.problem == "" {
		t.Fatal("initial check cannot record a miss")
	}
	vm = simulationFixtureRecheck(t, vm)
	run()
	pressForm(t, vm.sessionRows(), "Record miss")
	vm.sessions.cost = "1.5"
	vm.confirmStep()
	run()
	g := vm.sessions.guide
	if g.reserve > 6.5 || g.price <= 0 || len(vm.sessions.current.History) != 1 {
		t.Fatalf("bad remaining budget %+v", g)
	}
	pressForm(t, vm.guideRows(), "Other routes")
	if vm.guideActive() {
		t.Fatal("manual view is hidden")
	}
	pressForm(t, vm.guideRows(), "Back to copilot")
	if !vm.guideActive() {
		t.Fatal("guide lost")
	}
	// A new check with an unexpected change must be confirmed before spending.
	vm.item.Quality++
	vm = simulationFixtureRecheck(t, vm)
	if !vm.sessions.review || vm.canSpend() || vm.guideActive() {
		t.Fatal("did not stop for review")
	}
	vm.sessions.cost = "6.5"
	vm.confirmStep()
	if vm.canSpend() || len(vm.sessions.current.History) != 2 {
		t.Fatal("budget exhausted", vm.sessions.problem)
	}
}

func TestCopilotProtectsLocksAndStopsOnStaleProject(t *testing.T) {
	r := craft.TargetResult{Routes: []craft.TargetRoute{
		{Known: true, Chance: 1, Loss: .1, StepCosts: []float64{1}, Steps: []string{"Loss"}, Cost: 1, MaxCost: 1},
		{Known: true, Chance: 1, Estimated: true, StepCosts: []float64{1}, Steps: []string{"Risk"}, Cost: 1, MaxCost: 1},
	}}
	if x := pickAction(r, nil, 2); x.name != "" {
		t.Fatal(x)
	}
	retry := &craft.RetryOption{Action: "Retry", Cost: .2, Chance: .4, Reserve: 1}
	if x := pickAction(r, retry, .8); x.name != "" {
		t.Fatal(x)
	}
	if x := pickAction(r, retry, 1); x.name != "Retry" {
		t.Fatal(x)
	}
	vm := deskFixture(t)
	vm.target.keep = []string{"es"}
	vm.savePlan()
	s := *vm.sessions.current
	b := &copilotBackend{goals: vm.target.goalsCopy(), project: s.ID, revision: s.Revision, advice: nextAction{name: "Retry", price: 1}}
	id, _ := vm.target.begin()
	s.Status = project.Paused
	if err := vm.sessions.store.Save(&s); err != nil {
		t.Fatal(err)
	}
	vm.finishPlan(id, b, r, nil)
	if vm.canSpend() || !vm.sessions.stale || !strings.Contains(vm.sessions.problem, "changed") {
		t.Fatal("stale plan allowed")
	}
}

func TestCopilotRemovalStaysExcluded(t *testing.T) {
	vm := deskFixture(t)
	vm.attachSession(project.CraftSession{Current: vm.item, Goals: craft.GoalSet{Remove: []string{"fire"}}})
	if len(vm.target.remove) != 0 || len(vm.target.rules.Avoid) != 1 || vm.target.rules.Avoid[0] != "fire" {
		t.Fatal(vm.target.rules)
	}
}

func TestCopilotKeepsConditionalNextStepsVisible(t *testing.T) {
	r := craft.TargetRoute{Known: true, MaxCost: 4, Cost: 2, Chance: .2, Steps: []string{"Upgrade", "Add a suffix", "Add a prefix"}, StepCosts: []float64{1, 2, 3}, Choices: [][]craft.TargetChoice{{{When: "roll life", Next: 2}, {When: "roll resistance", Next: 3}, {Next: 6}}}}
	a := pickAction(craft.TargetResult{Routes: []craft.TargetRoute{r}}, nil, 4)
	if len(a.follow) != 2 || a.name != "Upgrade" || a.price != 1 || a.follow[1].Cost != 3 || a.follow[1].Action != "Add a prefix" || a.follow[0].Example != "If you roll life" {
		t.Fatal(a)
	}
}
