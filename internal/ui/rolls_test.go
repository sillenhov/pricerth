package ui

import (
	"pricerth/internal/craft"
	"pricerth/internal/price"
	"pricerth/internal/project"
	"testing"
	"time"
)

func TestRollLogRates(t *testing.T) {
	vm := deskFixture(t)
	vm.openRollLog(nil)
	v := &vm.desk.roll
	v.method, v.goal, v.expected = "Perfect", "T1", "25"
	for _, outcome := range []string{"Hit", "Miss", "Miss", "Blocked"} {
		left, _ := vm.deskRows()
		pressForm(t, left, outcome)
	}
	l, err := vm.sessions.store.LoadLibrary()
	if err != nil || len(l.Rolls) != 4 {
		t.Fatal(err, vm.desk.problem, l)
	}
	stats := l.RollStats("A", craft.RulesPatch)
	if len(stats) != 1 || stats[0].Misses != 2 || stats[0].Matched != 1 || stats[0].Predicted != 3 || stats[0].Expected != .75 || !stats[0].Check() || len(l.RollStats("B", craft.RulesPatch)) > 0 || len(l.RollStats("A", "other")) > 0 {
		t.Fatal(stats)
	}
	p := .2
	s := project.CraftSession{ID: "first", League: "A", History: []project.Entry{{Action: "Chaos Orb", At: time.Now(), Finish: &p}}}
	vm.sessions.current = &s
	for range 2 {
		vm.openRollLog(&s.History[0])
		if v.expected != "20" {
			t.Fatal(v)
		}
		left, _ := vm.deskRows()
		pressForm(t, left, "Hit")
	}
	l, err = vm.sessions.store.LoadLibrary()
	if err != nil || len(l.Rolls) != 5 {
		t.Fatal(err, l)
	}
}
func TestCompareFinishesContinued(t *testing.T) {
	vm := deskFixture(t)
	vm.target.keep = nil
	vm.res.Suggestions = &price.ListingPrices{Fair: 10}
	vm.craft = craftState{run: craftDone, advice: CraftAdvice{Finishes: []FinishPrice{{Name: "Sanctification", Known: true, Cost: 1, Values: []float64{10}, Samples: 1}}}}
	vm.target.result = craft.TargetResult{Routes: []craft.TargetRoute{
		{Steps: []string{"Try"}, Cost: 1, MaxCost: 2, Chance: .5, Known: true},
		{Steps: []string{"Risky"}, Cost: 1, MaxCost: 2, Chance: 1, Known: true, Estimated: true},
	}}
	vm.compareFinishRows()
	v := &vm.desk.risk.compare
	v.finished = "30"
	v.fallback = "6"
	left, _ := vm.compareFinishRows()
	pressForm(t, left, "Compare outcomes")
	_, r := vm.compareFinishRows()
	if !rowHas(r, "Continue crafting · +7 div", "") {
		t.Fatal(r)
	}
}
